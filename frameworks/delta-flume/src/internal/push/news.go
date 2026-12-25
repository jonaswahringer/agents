package push

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// news is what the user should know about one unit now.
type news struct {
	Message
	// topic is the same for everything about a unit until it starts from
	// nothing again, and about names it for a person.
	topic, about string
	// marks stand for the single things to know. A new one is worth a message,
	// and one that is gone is not.
	marks []string
	// waits is false for a pull request whose checks run. There is nothing to
	// say about it, but it is not handled either.
	waits bool
}

func newsOf(units []unit.Unit) (all []news) {
	for _, u := range units {
		about := fmt.Sprintf("%s (%s)", cut(u.Key.Subject, 60), u.Key.Project)
		n := news{topic: u.Key.String() + " " + u.Branch, about: about}
		what, body := "", u.Detail
		switch u.Status {
		case unit.InputRequired:
			what = "Question"
		case unit.Failed:
			what = "Failed"
		case unit.InReview:
			waits := with(u, unit.Waiting)
			if slices.ContainsFunc(waits, func(o unit.Output) bool { return !o.Ready }) {
				all = append(all, n)
				continue
			}
			what, body, n.URL = "Review", u.Message, waits[0].URL
			for _, o := range waits {
				if o.Problem != "" {
					body = "Not in order: " + o.Problem
				}
				n.marks = append(n.marks, mark(u.Run, o.URL, o.Version, o.Problem))
			}
		case unit.Landed:
			// When a human accepted something, they know about it.
			reports := with(u, unit.NotNeeded)
			if len(reports) == 0 || len(with(u, unit.Accepted)) > 0 {
				continue
			}
			what, body, n.URL = "New report", u.Message, reports[len(reports)-1].URL
		default:
			continue
		}
		n.waits, n.Loud = true, u.Status != unit.Landed
		n.Title, n.Body = what+": "+about, cut(body, 600)
		if n.marks == nil {
			n.marks = []string{mark(u.Run, what, body, n.URL)}
		}
		all = append(all, n)
	}
	return all
}

// mark is short, because the store keeps it. With the run in it, a second
// failure for the same reason is something new.
func mark(run int, what ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d %q", run, what)))[:16]
}

// handled takes the place of a message that no longer waits for anyone.
func handled(about string) Message {
	return Message{Title: "Handled: " + about, Body: "It no longer waits for you."}
}

// checking takes the place of one that will wait for the user again.
func checking(about string) Message {
	return Message{Title: "Checks run again: " + about, Body: "There is a new version. You hear when it is ready."}
}

func with(u unit.Unit, d unit.Decision) (outputs []unit.Output) {
	for _, o := range u.Outputs {
		if o.Decision == d {
			outputs = append(outputs, o)
		}
	}
	return outputs
}

// cut shortens a text to about so many bytes.
func cut(text string, most int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if len(text) <= most {
		return text
	}
	return strings.ToValidUTF8(text[:most], "") + "…"
}

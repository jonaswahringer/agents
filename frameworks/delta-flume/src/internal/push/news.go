package push

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// news is what the user should know about one unit, or about a report.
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

// news lists what the user has to decide, and what they have not read.
func (p *Pusher) news(units []unit.Unit, reports []unit.Report) (all []news) {
	for _, u := range units {
		topic, waits := u.Key.String()+" "+u.Branch, u.With(unit.Waiting)
		if !u.NeedsHuman() {
			if u.Status == unit.InReview {
				all = append(all, news{topic: topic})
			}
			continue
		}
		url := p.Inbox.Unit(u.Key)
		if url == "" && u.Status == unit.InReview {
			url = where(waits[0])
		}
		what, body := asks(u)
		marks := []string{mark(u.Run, what, body)}
		if u.Status == unit.InReview {
			marks = nil
			for _, o := range waits {
				marks = append(marks, mark(u.Run, o.URL, o.Version, o.Problem))
			}
		}
		all = append(all, tell(topic, u.Key, Message{Title: what, Body: body, URL: url, Loud: true}, marks...))
	}
	for _, r := range reports {
		url := p.Inbox.Report(r.ID)
		if url == "" {
			url = r.URL
		}
		all = append(all, tell(r.ID, r.Key, Message{Title: "New report", Body: r.Message, URL: url}, mark(0, r.ID)))
	}
	return all
}

// mark is short, because the store keeps it. With the run in it, a second
// failure for the same reason is something new.
func mark(run int, what ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d %q", run, what)))[:16]
}

// where opens an output. A route is nowhere yet.
func where(o unit.Output) string {
	if o.Route != (unit.Route{}) {
		return ""
	}
	return o.URL
}

func tell(topic string, k unit.Key, m Message, marks ...string) news {
	about := fmt.Sprintf("%s (%s)", cut(k.Subject, 60), k.Project)
	m.Title, m.Body = m.Title+": "+about, cut(m.Body, 600)
	return news{m, topic, about, marks, true}
}

// asks says what a unit needs from a human, and what they should know for it.
func asks(u unit.Unit) (what, body string) {
	switch u.Status {
	case unit.InputRequired:
		return "Question", u.Detail
	case unit.Failed:
		return "Failed", u.Detail
	}
	for _, o := range u.With(unit.Waiting) {
		if o.Problem != "" {
			return "Review", "Not in order: " + o.Problem
		}
		if to := o.Route; to != (unit.Route{}) {
			return "Review", fmt.Sprintf("Hand it to %s, priority %s? %s", to.Key, to.Priority, to.Message)
		}
	}
	return "Review", u.Message
}

// handled takes the place of a message that no longer waits for anyone.
func handled(about string) Message {
	return Message{Title: "Handled: " + about, Body: "It no longer waits for you."}
}

// checking takes the place of one that will wait for the user again.
func checking(about string) Message {
	return Message{Title: "Checks run again: " + about, Body: "There is a new version. You hear when it is ready."}
}

// cut shortens a text to about so many bytes.
func cut(text string, most int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if len(text) <= most {
		return text
	}
	return strings.ToValidUTF8(text[:most], "") + "…"
}

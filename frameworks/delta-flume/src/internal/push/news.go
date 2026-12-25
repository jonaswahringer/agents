package push

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// news is what the user should know about a unit now, or nil when there is
// nothing. about names the unit for a person.
func news(u unit.Unit) (about string, m *Message) {
	about = fmt.Sprintf("%s (%s)", cut(u.Key.Subject, 60), u.Key.Project)
	say := func(what, body, url string, loud bool) (string, *Message) {
		return about, &Message{ID: id(u), Title: what + ": " + about, Body: cut(body, 600), URL: url, Loud: loud}
	}
	switch u.Status {
	case unit.InputRequired:
		return say("Question", u.Detail, "", true)
	case unit.Failed:
		return say("Failed", u.Detail, "", true)
	case unit.InReview:
		waits := with(u, unit.Waiting)
		if slices.ContainsFunc(waits, func(o unit.Output) bool { return !o.Ready }) {
			return about, nil // its checks are not through
		}
		body := u.Message
		for _, o := range waits {
			if o.Problem != "" {
				body = "Not in order: " + o.Problem
			}
		}
		return say("Review", body, waits[0].URL, true)
	case unit.Landed:
		// When a human accepted something, they know about it.
		if reports := with(u, unit.NotNeeded); len(reports) > 0 && len(with(u, unit.Accepted)) == 0 {
			return say("New report", u.Message, reports[0].URL, false)
		}
	}
	return about, nil
}

// handled takes the place of a message that no longer waits for anyone.
func handled(s Sent) Message {
	return Message{ID: s.ID, Title: "Handled: " + s.About, Body: "It no longer waits for you."}
}

func with(u unit.Unit, d unit.Decision) (outputs []unit.Output) {
	for _, o := range u.Outputs {
		if o.Decision == d {
			outputs = append(outputs, o)
		}
	}
	return outputs
}

// id is the same for everything about a unit until it starts from nothing
// again. It says nothing about the unit to those who can read it.
func id(u unit.Unit) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(u.Key.String()+" "+u.Branch)))[:32]
}

func mark(m Message) string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q", []string{m.Title, m.Body, m.URL})))
}

// cut shortens a text to about so many bytes. A push cannot be longer than
// 4 KB with everything around it.
func cut(text string, most int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if len(text) <= most {
		return text
	}
	return strings.ToValidUTF8(text[:most], "") + "…"
}

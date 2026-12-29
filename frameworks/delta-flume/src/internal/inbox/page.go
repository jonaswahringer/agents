package inbox

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

var templates = template.Must(template.New("").Funcs(template.FuncMap{
	"kind": func(kind string) string { return strings.ReplaceAll(kind, "_", " ") },
	// A commit's first characters are what other places show.
	"short": func(version string) string { return version[:min(7, len(version))] },
}).ParseFS(files, "page.html", "messages.html"))

// page is everything on the inbox.
type page struct {
	Notice notice
	// Asked is true while another browser waits to be let in.
	Asked bool
	// State changes with what the page shows.
	State string
	// Desks are the places that take a new idea.
	Desks []string
	// Cards are the units that wait for the user, the newest one first.
	Cards        []card
	Unread, Read []report
	Others       []other
}

// notice says that something did not work, unless it is Good. About is the unit it is about, if
// there is one. Typed is what the user had written, so it is not lost.
type notice struct {
	Good  bool
	Text  string
	About unit.Key
	Typed string
}

// card is a unit that waits for the user. Exactly one of the three is true.
type card struct {
	unit.Unit
	Question, Failed, Review bool
	Title, Age               string
}

type report struct {
	unit.Report
	Title, Age string
}

// other is a unit that goes on by itself.
type other struct {
	Key                unit.Key
	Title, Status, Now string
}

func newPage(units []api.Unit, unread, read []unit.Report, now time.Time) (page, error) {
	all, err := json.Marshal([]any{units, unread})
	p := page{State: fmt.Sprintf("%x", sha256.Sum256(all))}
	for _, u := range units {
		if !u.NeedsHuman() {
			p.Others = append(p.Others, other{u.Key, title(u.Key, u.Message), words(u.Status), u.Waits})
			continue
		}
		p.Cards = append(p.Cards, card{
			Unit: u.Unit, Title: title(u.Key, u.Message), Age: ago(now.Sub(u.UpdatedAt)),
			Question: u.Status == unit.InputRequired, Failed: u.Status == unit.Failed, Review: u.Status == unit.InReview,
		})
	}
	slices.SortStableFunc(p.Cards, func(a, b card) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	for _, r := range unread {
		p.Unread = append(p.Unread, report{r, title(r.Key, r.Message), ago(now.Sub(r.At))})
	}
	for _, r := range read {
		p.Read = append(p.Read, report{r, title(r.Key, r.Message), ago(now.Sub(r.At))})
	}
	return p, err
}

// Pressing reports whether the card has to say its priority, because it is above
// the usual one.
func (c card) Pressing() bool { return c.Priority > unit.Normal }

func words(s unit.Status) string { return strings.ReplaceAll(string(s), "_", " ") }

// About names the unit that the notice is about, as the rest of the page does.
func (p page) About() string {
	for _, c := range p.Cards {
		if c.Key == p.Notice.About {
			return c.Title
		}
	}
	for _, o := range p.Others {
		if o.Key == p.Notice.About {
			return o.Title
		}
	}
	return p.Notice.About.Subject
}

// Waiting is how much there is to do.
func (p page) Waiting() int { return len(p.Cards) + len(p.Unread) }

// ago is a rough length of time in words.
func ago(d time.Duration) string {
	some := func(n int, what string) string {
		if n != 1 {
			what += "s"
		}
		return fmt.Sprintf("%d %s ago", n, what)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return some(int(d.Minutes()), "minute")
	case d < 48*time.Hour:
		return some(int(d.Hours()), "hour")
	}
	return some(int(d.Hours()/24), "day")
}

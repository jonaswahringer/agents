package unit

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

// chart is every arrow of the unit's statechart, as "from > to: why".
var chart = []string{
	"queued > running: start",
	"queued > failed: fail",
	"running > failed: fail",
	"running > input_required: ask",
	"running > in_review: open PR",
	"running > in_review: done", // an earlier run's PR is still open
	"running > closed: done",
	"running > queued: fail", // these four: a newer message waits
	"running > queued: ask",
	"running > queued: open PR",
	"running > queued: done",
	"input_required > running: answer",
	"input_required > queued: message",
	"in_review > landed: merge",
	"in_review > closed: close PR",
	"in_review > queued: message",
	"landed > queued: message",
	"closed > queued: message",
	"failed > queued: message",
	"failed > queued: retry",
}

var at = time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)

func submission(message string) Submission {
	return Submission{
		Key:     Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "lodash"},
		Message: message, Priority: Normal,
		TriggerName: "scan", TriggeredBy: "server", TriggeredAt: at,
	}
}

// TestLifecycleMatchesTheChart tries every step on every unit that can come up with up
// to three messages. The arrows it finds must be the chart's, no more and no
// fewer, and the rules must hold everywhere.
func TestLifecycleMatchesTheChart(t *testing.T) {
	const messages = 3
	type state struct {
		unit Unit
		sent int // messages the trigger has sent
		read int // newest message an agent was given
	}
	steps := map[string]func(*state) error{
		"message": func(s *state) error {
			if s.sent == messages {
				return fmt.Errorf("no more messages")
			}
			s.sent++
			_, err := s.unit.Receive(submission(fmt.Sprint(s.sent)), at)
			return err
		},
		"start": func(s *state) error {
			err := s.unit.Start("mac", 1, at)
			if err == nil {
				s.read = s.sent
			}
			return err
		},
		"fail":     func(s *state) error { return s.unit.Fail(at) },
		"open PR":  func(s *state) error { return s.unit.OpenPR(fmt.Sprintf("pr/%d", s.read), at) },
		"ask":      func(s *state) error { return s.unit.Ask(at) },
		"answer":   func(s *state) error { return s.unit.Answer(at) },
		"done":     func(s *state) error { return s.unit.Done(at) },
		"retry":    func(s *state) error { return s.unit.Retry(at) },
		"merge":    func(s *state) error { return s.unit.Merge(at) },
		"close PR": func(s *state) error { return s.unit.ClosePR(at) },
	}
	id := func(s state) string {
		text, err := json.Marshal(s.unit)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(string(text), s.sent, s.read)
	}

	first := state{unit: New(submission("1"), at), sent: 1}
	seen, arrows := map[string]bool{id(first): true}, map[string]bool{}
	for todo := []state{first}; len(todo) > 0; todo = todo[1:] {
		from := todo[0]
		before := id(from)
		for name, step := range steps {
			to := from
			err := step(&to)
			if id(from) != before {
				t.Fatalf("%s changed the unit it was copied from: %s", name, before)
			}
			if err != nil {
				if name != "message" && id(to) != before {
					t.Errorf("%s was refused and still changed %s", name, before)
				}
				continue
			}
			if to.unit.Status != from.unit.Status {
				arrows[fmt.Sprintf("%s > %s: %s", from.unit.Status, to.unit.Status, name)] = true
			}
			if broken := brokenRule(to.unit, to.sent, to.read); broken != "" {
				t.Errorf("%s after %s: %s", broken, name, id(to))
			}
			if !seen[id(to)] {
				seen[id(to)] = true
				todo = append(todo, to)
			}
		}
	}

	want := slices.Sorted(slices.Values(chart))
	if got := slices.Sorted(maps.Keys(arrows)); !slices.Equal(got, want) {
		t.Errorf("arrows in the code:\n%q\narrows on the chart:\n%q", got, want)
	}
	t.Logf("%d situations, %d arrows", len(seen), len(arrows))
}

// brokenRule names the first rule the unit breaks, if any.
func brokenRule(u Unit, sent, read int) string {
	open := 0
	for _, l := range u.Links {
		if l.PR == PROpen {
			open++
		}
	}
	switch {
	case open > 1:
		return "two open pull requests"
	case u.Status == InReview && open == 0:
		return "in review without an open pull request"
	case (u.Status == Landed || u.Status == Closed) && open > 0:
		return "finished with an open pull request"
	case u.Status == Landed && !slices.ContainsFunc(u.Links, func(l Link) bool { return l.PR == PRMerged }):
		return "landed without a merged pull request"
	case u.Status != Running && u.Status != Queued && u.Status != Failed && read != sent:
		return "stopped before an agent got the newest message"
	case u.Unread != (read != sent):
		return "unread is wrong"
	}
	return ""
}

func TestReceive(t *testing.T) {
	u := New(submission("lodash 4.17.20 is vulnerable"), at)
	later := at.Add(time.Hour)

	if fresh, err := u.Receive(submission("lodash 4.17.20 is vulnerable"), later); fresh || err != nil {
		t.Errorf("the same message: got %v, %v; want it dropped", fresh, err)
	}
	next := submission("lodash 4.17.21 is vulnerable")
	next.Priority = Critical
	if fresh, err := u.Receive(next, later); !fresh || err != nil {
		t.Errorf("a new message: got %v, %v; want it taken", fresh, err)
	}
	if u.Priority != Critical || u.Message != next.Message {
		t.Errorf("the unit kept the old submission: %+v", u.Submission)
	}
	if !u.QueuedAt.Equal(at) {
		t.Error("a new message must not cost a waiting unit its place")
	}
	other := next
	other.Key.Subject = "vite"
	if _, err := u.Receive(other, later); err == nil {
		t.Error("a submission for another key must be refused")
	}
}

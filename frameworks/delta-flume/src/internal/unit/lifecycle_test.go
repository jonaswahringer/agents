package unit

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// chart is every arrow of the unit's statechart, as "from > to: why".
var chart = []string{
	"queued > running: start",
	"running > failed: fail",
	"running > input_required: ask",
	"running > in_review: done", // an output waits for a decision
	"running > landed: done",    // there are outputs, and none waits
	"running > closed: done",    // nothing came of it
	"running > queued: fail",    // these three: a newer message waits
	"running > queued: ask",
	"running > queued: done",
	"input_required > queued: answer",
	"input_required > queued: message",
	"input_required > closed: drop",
	"in_review > landed: accept",
	"in_review > landed: turn down", // another output was accepted
	"in_review > closed: turn down",
	"in_review > queued: message",
	"in_review > queued: return",
	"in_review > queued: revise",
	"landed > queued: message",
	"closed > queued: message",
	"failed > queued: message",
	"failed > queued: retry",
	"failed > closed: drop",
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
// to two messages. The arrows it finds must be the chart's, no more and no
// fewer, and the rules must hold everywhere.
func TestLifecycleMatchesTheChart(t *testing.T) {
	const messages = 2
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
			err := s.unit.Start("mac", Terms{1, 60}, at)
			if err == nil {
				s.read = s.sent
			}
			return err
		},
		"fail":                func(s *state) error { return s.unit.Fail(at) },
		"hand in a PR":        func(s *state) error { return s.unit.HandIn("pull_request", "pr", true, at) },
		"hand in a prototype": func(s *state) error { return s.unit.HandIn("prototype", "prototype", true, at) },
		"hand in a report":    func(s *state) error { return s.unit.HandIn("report", "report", false, at) },
		"ask":                 func(s *state) error { return s.unit.Ask(at) },
		"answer":              func(s *state) error { return s.unit.Answer("yes", at) },
		"done":                func(s *state) error { return s.unit.Done(at) },
		"retry":               func(s *state) error { return s.unit.Retry("skip the slow test", at) },
		"return":              func(s *state) error { return s.unit.Return("a check failed", at) },
		"revise":              func(s *state) error { return s.unit.Revise("shorter, please", at) },
		"drop":                func(s *state) error { return s.unit.Drop(at) },
		"present":             func(s *state) error { return s.unit.Present("pr", "v1", "", false, at) },
		"withdraw":            func(s *state) error { return s.unit.Withdraw("pr", at) },
		// What follows the colon is not part of the arrow's name.
		"accept: PR":           func(s *state) error { return s.unit.Accept("pr", at) },
		"accept: prototype":    func(s *state) error { return s.unit.Accept("prototype", at) },
		"turn down: PR":        func(s *state) error { return s.unit.TurnDown("pr", at) },
		"turn down: prototype": func(s *state) error { return s.unit.TurnDown("prototype", at) },
	}
	id := func(s state) string {
		s.unit.Run = 0 // counts up forever, and no step depends on it
		if s.unit.Branch != "" {
			s.unit.Branch = "a branch" // has the run in its name
		}
		if s.unit.Note != "" {
			s.unit.Note = "a note" // no step looks at what it says
		}
		// No step depends on the order in which they were handed in.
		s.unit.Outputs = slices.SortedFunc(slices.Values(s.unit.Outputs), func(a, b Output) int { return strings.Compare(a.URL, b.URL) })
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
			if err != nil {
				if name != "message" && id(to) != before {
					t.Errorf("%s was refused and still changed %s", name, before)
				}
				continue
			}
			if to.unit.Status != from.unit.Status {
				why, _, _ := strings.Cut(name, ":")
				arrows[fmt.Sprintf("%s > %s: %s", from.unit.Status, to.unit.Status, why)] = true
			}
			if broken := brokenRule(to.unit, to.sent, to.read); broken != "" {
				t.Errorf("%s after %s: %s", broken, name, id(to))
			}
			if next := id(to); !seen[next] {
				seen[next] = true
				todo = append(todo, to)
			}
		}
		if id(from) != before {
			t.Fatalf("a step changed the unit it was copied from: %s", before)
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
	has := func(d Decision) bool {
		return slices.ContainsFunc(u.Outputs, func(o Output) bool { return o.Decision == d })
	}
	finished := u.Status == Landed || u.Status == Closed
	switch {
	case u.Status == InReview && !has(Waiting):
		return "in review, and no output waits for a decision"
	case finished && has(Waiting):
		return "finished, and an output still waits for a decision"
	case u.Status == Landed && !has(Accepted) && !has(NotNeeded):
		return "landed without an output that counts"
	case u.Status != Running && u.Status != Queued && u.Status != Failed && read != sent:
		return "stopped before an agent got the newest message"
	case u.Unread != (read != sent):
		return "unread is wrong"
	case u.Note != "" && u.Status != Queued && u.Status != Running && u.Status != Failed:
		return "a note is left over from an earlier run"
	case u.Status == Running && u.Given == "":
		return "running without a message"
	case u.Returned > MaxReturns:
		return "it went back to its agent too often"
	}
	return ""
}

// TestOutputs plays the runs that a vessel can end with.
func TestOutputs(t *testing.T) {
	pr := func(u *Unit) error { return u.HandIn("pull_request", "pr", true, at) }
	page := func(u *Unit) error { return u.HandIn("prototype", "page", true, at) }
	report := func(u *Unit) error { return u.HandIn("report", "report", false, at) }
	accept := func(url string) func(*Unit) error { return func(u *Unit) error { return u.Accept(url, at) } }
	turnDown := func(url string) func(*Unit) error { return func(u *Unit) error { return u.TurnDown(url, at) } }
	done := func(u *Unit) error { return u.Done(at) }
	again := func(u *Unit) error {
		if _, err := u.Receive(submission("a newer version"), at); err != nil {
			return err
		}
		return u.Start("mac", Terms{1, 60}, at)
	}
	type steps = []func(*Unit) error

	for name, tc := range map[string]struct {
		steps   steps
		want    Status
		outputs int
	}{
		"nothing to do":                        {steps{done}, Closed, 0},
		"only a report":                        {steps{report, done}, Landed, 1},
		"a PR":                                 {steps{pr, done}, InReview, 1},
		"a PR, merged":                         {steps{pr, done, accept("pr")}, Landed, 1},
		"a PR, turned down":                    {steps{pr, done, turnDown("pr")}, Closed, 1},
		"a PR and its report, turned down":     {steps{pr, report, done, turnDown("pr")}, Closed, 2},
		"two to decide, one accepted":          {steps{pr, page, done, accept("pr")}, InReview, 2},
		"two to decide, one of each":           {steps{pr, page, done, accept("pr"), turnDown("page")}, Landed, 2},
		"the open PR is updated":               {steps{pr, done, again, pr, done}, InReview, 1},
		"a merged PR, then nothing to do":      {steps{pr, done, accept("pr"), again, done}, Closed, 0},
		"merged while a newer message is read": {steps{pr, done, again, accept("pr"), done}, Landed, 1},
	} {
		u := New(submission("lodash 4.17.20 is vulnerable"), at)
		if err := u.Start("mac", Terms{1, 60}, at); err != nil {
			t.Fatal(err)
		}
		for i, step := range tc.steps {
			if err := step(&u); err != nil {
				t.Fatalf("%s: step %d: %v", name, i+1, err)
			}
		}
		if u.Status != tc.want || len(u.Outputs) != tc.outputs {
			t.Errorf("%s: got %s with %d outputs, want %s with %d", name, u.Status, len(u.Outputs), tc.want, tc.outputs)
		}
	}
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

// TestStands: what a human accepted is not replaced by what comes after it,
// until the unit is over.
func TestStands(t *testing.T) {
	first, second := submission("idea one"), submission("idea two")
	first.Stands, first.Priority = true, High
	second.Stands, second.Priority = true, Low
	start := func(u *Unit) error { return u.Start("mac", Terms{1, 60}, at) }
	for name, tc := range map[string]struct {
		before func(u *Unit) error
		want   string
	}{
		"it waits":             {func(*Unit) error { return nil }, "idea one" + also + "idea two"},
		"its agent works":      {start, "idea one" + also + "idea two"},
		"its agent failed":     {func(u *Unit) error { return errors.Join(start(u), u.Fail(at)) }, "idea one" + also + "idea two"},
		"its agent had it all": {func(u *Unit) error { return errors.Join(start(u), u.Done(at)) }, "idea two"},
	} {
		u := New(first, at)
		if err := tc.before(&u); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if fresh, err := u.Receive(second, at); !fresh || err != nil || u.Message != tc.want {
			t.Errorf("%s: got %v, %v and %q, want %q", name, fresh, err, u.Message, tc.want)
		}
		if tc.want != second.Message && u.Priority != High {
			t.Errorf("%s: got priority %v, want the highest one", name, u.Priority)
		}
	}
}

// TestOldRun gives a unit to a second agent and lets the first one speak up.
func TestOldRun(t *testing.T) {
	u := New(submission("lodash 4.17.20 is vulnerable"), at)
	if err := u.In(0); !errors.Is(err, ErrOldRun) {
		t.Errorf("a unit that never ran: %v", err)
	}
	for _, step := range []error{u.Start("mac", Terms{1, 60}, at), u.In(1), u.Fail(at), u.Retry("", at), u.Start("linux", Terms{1, 60}, at), u.In(2)} {
		if step != nil {
			t.Fatal(step)
		}
	}
	if err := u.In(1); !errors.Is(err, ErrOldRun) {
		t.Errorf("the first agent: %v", err)
	}
	if err := errors.Join(u.Done(at), u.In(2)); !errors.Is(err, ErrOldRun) {
		t.Errorf("an agent that is done: %v", err)
	}
}

// TestNotes: what a human said gets to an agent, even when a start fails.
func TestNotes(t *testing.T) {
	u := New(submission("a PR"), at)
	start := func() error { return u.Start("mac", Terms{1, 60}, at) }
	for _, step := range []error{start(), u.Ask(at), u.Answer("use MIT", at), start(), u.Fail(at), u.Retry("and hurry", at), start()} {
		if step != nil {
			t.Fatal(step)
		}
	}
	if u.Note != "use MIT\n\nand hurry" {
		t.Errorf("the note is %q", u.Note)
	}
	if err := u.Done(at); err != nil || u.Note != "" {
		t.Errorf("after the run: %q, %v", u.Note, err)
	}
}

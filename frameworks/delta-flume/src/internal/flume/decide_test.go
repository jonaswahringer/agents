package flume

import (
	"errors"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// presented is a world with a pull request that waits for a human.
func presented(t *testing.T) (*world, *service, Seen, func() unit.Unit) {
	w, s, is := reviewed(t)
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	s.is.State = output.Good
	u := is(unit.InReview, true)
	return w, s, Seen{u.Key, u.Run, url, "v1"}, func() unit.Unit {
		t.Helper()
		u, err := w.db.Unit(t.Context(), seenKey)
		if err != nil {
			t.Fatal(err)
		}
		return *u
	}
}

var seenKey = key("dependencies", "a")

func TestAccept(t *testing.T) {
	w, s, seen, now := presented(t)
	for name, old := range map[string]Seen{
		"an old version": {seenKey, 1, url, "v0"}, "an old run": {seenKey, 0, url, "v1"}, "another output": {seenKey, 1, "https://pr/2", "v1"},
	} {
		if err := w.Accept(t.Context(), old, "iphone"); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := w.Accept(t.Context(), Seen{Key: key("dependencies", "none")}, "iphone"); !errors.Is(err, ErrUnknown) {
		t.Errorf("no such unit: %v", err)
	}
	s.err = errors.New("the rules say no")
	if err := w.Accept(t.Context(), seen, "iphone"); err == nil || now().Status != unit.InReview {
		t.Errorf("the service refuses: %v, %s", err, now().Status)
	}
	s.err, s.queues = nil, true
	if err := w.Accept(t.Context(), seen, "iphone"); !errors.Is(err, output.ErrLater) || now().Status != unit.InReview {
		t.Errorf("it is accepted later: %v, %s", err, now().Status)
	}
	s.queues = false
	if err := w.Accept(t.Context(), seen, "iphone"); err != nil {
		t.Fatal(err)
	}
	if u := now(); u.Status != unit.Landed || !strings.Contains(u.Detail, "accepted by iphone") {
		t.Errorf("got %s, %s", u.Status, u.Detail)
	}
	if err := w.Accept(t.Context(), seen, "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("a second time: %v", err)
	}
}

// TestAcceptMeetsTheChecks: the regular look sees the merge first.
func TestAcceptMeetsTheChecks(t *testing.T) {
	w, s, seen, now := presented(t)
	s.meanwhile = func() {
		s.meanwhile = nil
		w.step(seenKey, func(u *unit.Unit) error { return u.Accept(url, w.now) })
	}
	if err := w.Accept(t.Context(), seen, "iphone"); err != nil || now().Status != unit.Landed {
		t.Errorf("got %v, %s", err, now().Status)
	}
}

func TestTurnDown(t *testing.T) {
	w, s, seen, now := presented(t)
	if err := w.TurnDown(t.Context(), seen, "iphone"); err != nil || now().Status != unit.Closed || s.is.State != output.TurnedDown {
		t.Errorf("got %v, %s, and over there %s", err, now().Status, s.is.State)
	}
}

func TestRevise(t *testing.T) {
	w, _, seen, now := presented(t)
	if err := w.Revise(t.Context(), seen, "shorter, please", "iphone"); err != nil || now().Status != unit.Queued || now().Outputs[0].Ready {
		t.Fatalf("got %v, %+v", err, now())
	}
	if err := w.Accept(t.Context(), seen, "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("accepting what is being changed: %v", err)
	}
	if work := w.turn(2); !strings.Contains(work.Update, "shorter, please") {
		t.Errorf("the agent is not told: %s", work.Update)
	}
	if err := w.Revise(t.Context(), seen, "longer, please", "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("on a page that is old: %v", err)
	}
}

func TestAnswerAndDrop(t *testing.T) {
	w, s, seen, now := presented(t)
	ask := func(run int) {
		t.Helper()
		w.sync("tower", api.Report{Capacity: 1}, "a")
		if err := w.Ask(t.Context(), "tower", api.Asked{Run: api.Run{Key: seenKey, Run: run}, Question: "MIT or GPL?"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Drop(t.Context(), seen, "iphone"); !errors.Is(err, ErrChanged) || s.is.State == output.TurnedDown {
		t.Errorf("dropping what is in review: %v", err)
	}
	if err := w.Revise(t.Context(), seen, "which licence?", "iphone"); err != nil {
		t.Fatal(err)
	}
	ask(2)
	if err := w.Answer(t.Context(), seen, "MIT", "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("an answer from an old page: %v", err)
	}
	seen.Run = 2
	if err := w.Answer(t.Context(), seen, "MIT", "iphone"); err != nil || now().Status != unit.Queued || now().Note != "MIT" {
		t.Errorf("got %v, %+v", err, now())
	}
	if err := w.Answer(t.Context(), seen, "GPL", "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("a second answer: %v", err)
	}
	ask(3)
	seen.Run = 3
	if err := w.Drop(t.Context(), seen, "iphone"); err != nil || now().Status != unit.Closed || s.is.State != output.TurnedDown {
		t.Errorf("got %v, %s, and over there %s", err, now().Status, s.is.State)
	}
}

func TestTryAgain(t *testing.T) {
	w, _, seen, now := presented(t)
	if err := w.Revise(t.Context(), seen, "", "iphone"); !errors.Is(err, ErrEmpty) {
		t.Errorf("no word on what to change: %v", err)
	}
	if err := w.Revise(t.Context(), seen, "shorter", "iphone"); err != nil {
		t.Fatal(err)
	}
	w.sync("tower", api.Report{Capacity: 1}, "a")
	if err := w.TryAgain(t.Context(), seen, "", "iphone"); !errors.Is(err, ErrChanged) {
		t.Errorf("on a page that is old: %v", err)
	}
	seen.Run = 2
	if err := w.TryAgain(t.Context(), seen, "", "iphone"); !errors.Is(err, ErrChanged) || now().Status != unit.Running {
		t.Errorf("it is running: %v, %s", err, now().Status)
	}
	w.sync("tower", api.Report{Capacity: 1, Ended: []api.Ended{{Run: api.Run{Key: seenKey, Run: 2}, Reason: "no space"}}})
	if err := w.TryAgain(t.Context(), seen, "", "iphone"); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestWithoutTheService(t *testing.T) {
	w, _, seen, now := presented(t)
	why := errors.New("gh is not there")
	w.Services[output.PullRequest] = Missing{why}
	for name, do := range map[string]func() error{
		"accept":    func() error { return w.Accept(t.Context(), seen, "iphone") },
		"turn down": func() error { return w.TurnDown(t.Context(), seen, "iphone") },
	} {
		if err := do(); !errors.Is(err, why) || now().Status != unit.InReview {
			t.Errorf("%s: got %v, and the unit is %s", name, err, now().Status)
		}
	}
}

func TestForeignOutputs(t *testing.T) {
	w, s := newWorld(t), new(service)
	w.Services = map[string]Service{output.PullRequest: s}
	w.submit(seenKey, unit.Low)
	w.sync("mac", api.Report{Capacity: 1}, "a")
	o := api.HandedIn{Run: api.Run{Key: seenKey, Run: 1}, Kind: output.PullRequest, URL: "https://foreign/1"}
	if err := w.HandIn(t.Context(), "mac", o); !errors.Is(err, ErrForeign) {
		t.Errorf("got %v", err)
	}
}

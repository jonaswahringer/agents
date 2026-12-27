package flume

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// service answers what the test sets.
type service struct {
	is    output.Status
	err   error
	calls int
	// explained is how often someone has asked why.
	explained int
	// meanwhile happens while the service is asked.
	meanwhile func()
	// queues makes it accept later, and not at once.
	queues bool
}

func (s *service) Status(context.Context, string) (output.Status, error) {
	s.calls++
	if s.meanwhile != nil {
		s.meanwhile()
	}
	return s.is, s.err
}

func (s *service) Explain(context.Context, string) (string, error) {
	s.explained++
	return "all about: " + s.is.Problem, s.err
}

func (s *service) Accept(_ context.Context, o unit.Output) error {
	if s.err == nil && o.Version == s.is.Version && !s.queues {
		s.is.State = output.Accepted
	}
	return s.err
}

func (s *service) TurnDown(context.Context, unit.Output) error {
	if s.err == nil {
		s.is.State = output.TurnedDown
	}
	return s.err
}

func (s *service) Belongs(_ context.Context, origin, url string) (bool, error) {
	return origin == "origin" && !strings.HasPrefix(url, "https://foreign"), nil
}

const url = "https://pr/1"

// reviewed is a world with one unit whose agent has handed in a pull request.
func reviewed(t *testing.T) (*world, *service, func(want unit.Status, ready bool) unit.Unit) {
	w, s := newWorld(t), &service{is: output.Status{State: output.Pending, Version: "v1"}}
	w.Services = map[string]Service{output.PullRequest: s}
	w.submit(key("dependencies", "a"), unit.Low)
	w.turn(1)
	return w, s, func(want unit.Status, ready bool) unit.Unit {
		t.Helper()
		if err := w.check(t.Context()); err != nil {
			t.Fatal(err)
		}
		all, err := w.db.Units(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if u := all[0]; u.Status != want || u.Outputs[0].Ready != ready {
			t.Fatalf("the unit is %s and ready %v (%s), want %s and %v", u.Status, u.Outputs[0].Ready, u.Detail, want, ready)
		}
		return all[0]
	}
}

// turn is one run that hands in the pull request.
func (w *world) turn(run int) (work api.Work) {
	w.Helper()
	k := api.Run{Key: key("dependencies", "a"), Run: run}
	work = w.sync("tower", api.Report{Capacity: 1}, "a")[0]
	if err := errors.Join(
		w.HandIn(w.Context(), "tower", api.HandedIn{Run: k, Kind: output.PullRequest, URL: url}),
		w.Done(w.Context(), "tower", k),
	); err != nil {
		w.Fatal(err)
	}
	return work
}

func TestAGreenPullRequest(t *testing.T) {
	w, s, is := reviewed(t)
	is(unit.InReview, false)
	w.waiting(key("dependencies", "a"), "waits for the checks of "+url)
	w.now = w.now.Add(settle)
	s.is.State = output.Good
	if u := is(unit.InReview, true); u.Outputs[0].Version != "v1" || u.Outputs[0].Problem != "" {
		t.Errorf("got %+v", u.Outputs[0])
	}
	w.waiting(key("dependencies", "a"), "waits for your decision on "+url)

	// While a human thinks, it is not looked at every time.
	calls := s.calls
	is(unit.InReview, true)
	if s.calls != calls {
		t.Error("it was looked at again at once")
	}
	w.now = w.now.Add(later)
	s.is.State = output.Accepted
	is(unit.Landed, true)
}

func TestNoChecks(t *testing.T) {
	w, s, is := reviewed(t)
	s.is = output.Status{State: output.Good, Version: "v1", Unchecked: true}
	is(unit.InReview, false) // they may only not be there yet
	w.now = w.now.Add(settle)
	if u := is(unit.InReview, true); !u.Outputs[0].Unchecked {
		t.Error("a human does not hear that nothing has tested it")
	}
	w.now = w.now.Add(later)
	s.is.Unchecked = false
	if u := is(unit.InReview, true); u.Outputs[0].Unchecked {
		t.Error("a check has passed since, and it still says that none ran")
	}
}

func TestANewVersion(t *testing.T) {
	w, s, is := reviewed(t)
	s.is.State = output.Good
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	s.is.Version = "v2" // its checks are not there yet
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	if u := is(unit.InReview, true); u.Outputs[0].Version != "v2" {
		t.Errorf("got %+v", u.Outputs[0])
	}
	// Someone pushes to it while a human thinks.
	s.is.Version = "v3"
	w.now = w.now.Add(later)
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	is(unit.InReview, true)
}

// TestAUnitThatMovesOn: something happens to the unit while the service is
// asked, so the answer is about what was there before.
func TestAUnitThatMovesOn(t *testing.T) {
	w, s, is := reviewed(t)
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	s.is.State = output.Good
	s.meanwhile = func() {
		s.meanwhile = nil
		w.step(key("dependencies", "a"), func(u *unit.Unit) error {
			again := u.Submission
			again.Message = "something new"
			_, err := u.Receive(again, w.now)
			return err
		})
		w.turn(2)
	}
	is(unit.InReview, false)
}

func TestABrokenPullRequest(t *testing.T) {
	w, s, is := reviewed(t)
	s.is.State, s.is.Problem = output.Broken, "lint failed"
	for run := 2; run <= 3; run++ {
		is(unit.InReview, false)
		w.now = w.now.Add(settle)
		is(unit.Queued, false)
		if work := w.turn(run); !strings.Contains(work.Update, "all about: lint failed") {
			t.Errorf("the agent is not told: %s", work.Update)
		}
	}
	// It had its chances, so a human decides.
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	if u := is(unit.InReview, true); u.Outputs[0].Problem != "all about: lint failed" {
		t.Errorf("got %+v", u.Outputs[0])
	}
	w.waiting(key("dependencies", "a"), "waits for your decision on "+url+", which is not in order: all about: lint failed")
	explained := s.explained
	w.now = w.now.Add(later)
	is(unit.InReview, true)
	if s.explained != explained {
		t.Error("it asks again why, although nothing has changed")
	}
	w.now = w.now.Add(later)
	s.is.State, s.is.Problem = output.Good, ""
	if u := is(unit.InReview, true); u.Outputs[0].Problem != "" {
		t.Errorf("it is in order now: %+v", u.Outputs[0])
	}
	s.is.State = output.TurnedDown
	w.now = w.now.Add(later)
	is(unit.Closed, true)
}

func TestAConflictAfterItWasReady(t *testing.T) {
	w, s, is := reviewed(t)
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	s.is.State = output.Good
	is(unit.InReview, true)
	w.now = w.now.Add(later)
	s.is.State, s.is.Problem = output.Broken, "It conflicts with the default branch."
	is(unit.Queued, false)
	// While it waits for its agent, it is looked at now and then.
	calls := s.calls
	is(unit.Queued, false)
	if s.calls != calls {
		t.Error("it was looked at again at once")
	}
	w.now = w.now.Add(later)
	is(unit.Queued, false)
	if s.calls != calls+1 {
		t.Error("it was not looked at again")
	}
}

func TestChecksThatHang(t *testing.T) {
	w, _, is := reviewed(t)
	is(unit.InReview, false)
	w.now = w.now.Add(patience)
	if u := is(unit.InReview, true); !strings.Contains(u.Outputs[0].Problem, "two hours") {
		t.Errorf("got %+v", u.Outputs[0])
	}
}

func TestAServiceThatIsAway(t *testing.T) {
	w, s, is := reviewed(t)
	s.err = errors.New("no network")
	if err := w.check(t.Context()); err == nil {
		t.Error("nobody hears of it")
	}
	w.now = w.now.Add(patience)
	if err := w.check(t.Context()); err == nil {
		t.Error("nobody hears of it any more")
	}
	shown := func() string {
		all, err := w.db.Units(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all[0].Outputs[0].Problem
	}
	first := shown()
	s.err = errors.New("another port")
	w.now = w.now.Add(later)
	w.check(t.Context())
	if first == "" || shown() != first {
		t.Errorf("a human is shown %q and then %q", first, shown())
	}
	s.err, s.is.State = nil, output.Good
	w.now = w.now.Add(later)
	is(unit.InReview, false)
	w.now = w.now.Add(settle)
	if u := is(unit.InReview, true); u.Outputs[0].Problem != "" {
		t.Errorf("got %+v", u.Outputs[0])
	}
}

func TestOutputsWithoutAService(t *testing.T) {
	w, _, is := reviewed(t)
	w.Services = nil
	is(unit.InReview, true)
	k := api.Run{Key: key("dependencies", "b"), Run: 1}
	w.submit(k.Key, unit.Low)
	w.sync("tower", api.Report{Capacity: 1}, "b")
	if err := w.HandIn(t.Context(), "tower", api.HandedIn{Run: k, Kind: "email", URL: url}); !errors.Is(err, ErrKind) {
		t.Errorf("a kind the vessel does not have: %v", err)
	}
	if err := w.HandIn(t.Context(), "mini", api.HandedIn{Run: k, Kind: output.PullRequest, URL: url}); !errors.Is(err, unit.ErrOldRun) {
		t.Errorf("another node: %v", err)
	}
}

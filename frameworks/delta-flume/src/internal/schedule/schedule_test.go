package schedule

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/delta"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// world is a clock whose time and instances the test sets.
type world struct {
	*testing.T
	*Clock
	db     *store.DB
	now    time.Time
	all    []project.Instance
	broken error // reading some other instance fails
	refuse error // nothing can be handed in
}

func (w *world) Instances(context.Context) ([]project.Instance, error) { return w.all, w.broken }
func (w *world) Check(context.Context, unit.Key) error                 { return w.refuse }

func newWorld(t *testing.T, schedules ...string) *world {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := &world{T: t, db: db, now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)} // a Friday
	clock, log := func() time.Time { return w.now }, slog.New(slog.DiscardHandler)
	w.Clock = &Clock{Projects: w, Store: db, Intake: &delta.Intake{Store: db, Vessels: w, Log: log, Now: clock}, Log: log, Now: clock}
	for i, text := range schedules {
		w.all = append(w.all, project.Instance{Project: "tiro", Name: string(rune('a' + i)), Instance: vessel.Instance{Vessel: vessel.Ref{Type: "maintenance", Version: 1}}})
		w.reschedule(i, text)
	}
	return w
}

func (w *world) reschedule(i int, text string) {
	w.Helper()
	if text == "" {
		return
	}
	s, err := vessel.ParseSchedule(text)
	if err != nil {
		w.Fatal(err)
	}
	w.all[i].Schedule = s
}

// after lets time go by and the clock look, and returns the first instance's
// round.
func (w *world) after(d time.Duration) *unit.Unit {
	w.Helper()
	w.now = w.now.Add(d)
	err := w.look(w.Context())
	for _, want := range []error{w.broken, w.refuse} {
		if want != nil && !errors.Is(err, want) {
			w.Errorf("got %v, want %v", err, want)
		}
	}
	if w.broken == nil && w.refuse == nil && err != nil {
		w.Error(err)
	}
	u, err := w.db.Unit(w.Context(), w.all[0].Key(Subject))
	if err != nil {
		w.Fatal(err)
	}
	return u
}

func (w *world) change(step func(*unit.Unit) error) {
	w.Helper()
	err := w.db.Change(w.Context(), w.all[0].Key(Subject), func(u *unit.Unit) (*unit.Unit, string, error) { return u, "", step(u) })
	if err != nil {
		w.Fatal(err)
	}
}

const day = 24 * time.Hour

func TestRounds(t *testing.T) {
	w := newWorld(t, "every sunday at 05:00", "")
	w.broken = errors.New("another instance has a mistake")
	if u := w.after(0); u != nil {
		t.Fatalf("a new instance waits for its first time, and it has %+v", u)
	}
	if u := w.after(day); u != nil {
		t.Fatalf("on Saturday it has %+v", u)
	}
	// The server was off on Sunday, and on the one after.
	u := w.after(9 * day)
	if u == nil || u.Status != unit.Queued || u.Priority != unit.Low || u.TriggerName != Trigger || u.Key.String() != "maintenance/tiro/a/round" {
		t.Fatalf("the round is %+v", u)
	}
	first := u.Message
	if again := w.after(time.Minute); again.Message != first || again.Run != u.Run {
		t.Errorf("it started again: %+v", again)
	}
	// The last one still waits in the queue a week later.
	if u := w.after(7 * day); u.Message != first {
		t.Errorf("a second round came on top: %q", u.Message)
	}
	w.change(func(u *unit.Unit) error {
		return errors.Join(u.Start("mac", unit.Terms{VesselVersion: 1, Allowance: 60}, w.now), u.HandIn("pull_request", "https://pr", true, w.now), u.Done(w.now))
	})
	// One that waits for a review is taken up again.
	if u := w.after(7 * day); u.Status != unit.Queued || u.Message == first || len(u.With(unit.Waiting)) != 1 {
		t.Errorf("the next round is %+v", u)
	}
	all, err := w.db.Units(t.Context(), unit.Unfinished...)
	if err != nil || len(all) != 1 {
		t.Errorf("an instance without a schedule got a round: %+v, %v", all, err)
	}
}

func TestPausedAndRescheduled(t *testing.T) {
	w := newWorld(t, "every day at 05:00")
	w.after(0)
	w.all[0].Paused = true
	if u := w.after(3 * day); u != nil {
		t.Errorf("it is paused and has %+v", u)
	}
	w.all[0].Paused = false
	if u := w.after(time.Hour); u != nil {
		t.Errorf("what it missed while paused is over, and it has %+v", u)
	}
	// Today is Monday. Last Saturday belongs to no schedule that it had then.
	w.reschedule(0, "every saturday at 05:00")
	if u := w.after(time.Hour); u != nil {
		t.Errorf("a new schedule starts with %+v", u)
	}
	// The schedule is gone for a while, and comes back as it was.
	saturdays := w.all[0].Schedule
	w.all[0].Schedule = vessel.Schedule{}
	w.after(time.Hour)
	w.all[0].Schedule = saturdays
	if u := w.after(14 * day); u != nil {
		t.Errorf("a schedule that came back starts with %+v", u)
	}
	if u := w.after(5 * day); u == nil {
		t.Fatal("it has no round on Saturday")
	}
	w.change(func(u *unit.Unit) error {
		return errors.Join(u.Start("mac", unit.Terms{VesselVersion: 1, Allowance: 60}, w.now), u.Done(w.now))
	})
	// It moves to later on the day of a round.
	w.now = time.Date(2027, 1, 23, 6, 0, 0, 0, time.UTC)
	w.after(0)
	w.change(func(u *unit.Unit) error {
		return errors.Join(u.Start("mac", unit.Terms{VesselVersion: 1, Allowance: 60}, w.now), u.Done(w.now))
	})
	w.reschedule(0, "every saturday at 18:00")
	w.after(time.Hour)
	if u := w.after(12 * time.Hour); u.Status != unit.Queued {
		t.Errorf("the later round of the day is lost: %+v", u)
	}
}

func TestAFileThatIsGone(t *testing.T) {
	w := newWorld(t, "every day at 05:00", "every day at 05:00")
	w.after(0)
	both := w.all
	w.all = both[:1]
	w.after(time.Minute)
	w.all = both
	w.after(day)
	if u, err := w.db.Unit(t.Context(), both[1].Key(Subject)); err != nil || u != nil {
		t.Errorf("a file that came back starts at once: %+v, %v", u, err)
	}
	// One that cannot be read for a while is not gone.
	w.all, w.broken = both[:1], errors.New("a mistake in the file")
	w.after(time.Minute)
	w.all, w.broken = both, nil
	w.after(day)
	if u, err := w.db.Unit(t.Context(), both[1].Key(Subject)); err != nil || u == nil {
		t.Errorf("a file that was broken has no round: %v", err)
	}
}

func TestARoundThatCannotStart(t *testing.T) {
	w := newWorld(t, "every day at 05:00")
	w.after(0)
	w.refuse = errors.New("the project cannot be cloned")
	if u := w.after(day); u != nil {
		t.Fatalf("got %+v", u)
	}
	w.refuse = nil
	if u := w.after(time.Minute); u == nil {
		t.Error("it is not tried again")
	}
}

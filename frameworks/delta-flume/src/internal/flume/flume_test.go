package flume

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// world is a flume with a clock that the test moves, and two instances:
// dependencies runs anywhere, and app needs macos.
type world struct {
	*testing.T
	*Flume
	db        *store.DB
	now       time.Time
	instances map[string]vessel.Instance
}

func (w *world) Find(ctx context.Context, key unit.Key) (vessel.Instance, error) {
	return w.Instance(ctx, key)
}

func (w *world) Instance(_ context.Context, key unit.Key) (vessel.Instance, error) {
	i, ok := w.instances[key.Instance]
	if !ok {
		return i, fmt.Errorf("%w vessel instance %s", project.ErrUnknown, key.Instance)
	}
	return i, nil
}

func (w *world) Instances(context.Context) (all []project.Instance, err error) {
	for _, name := range slices.Sorted(maps.Keys(w.instances)) {
		all = append(all, project.Instance{Project: "tiro", Name: name, Instance: w.instances[name]})
	}
	return all, errors.New("one more has a mistake")
}

func (w *world) List(context.Context) ([]project.Project, error) {
	return []project.Project{{Name: "tiro", Repo: "origin"}}, nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "delta-flume.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	v1 := vessel.Ref{Type: "maintenance", Version: 1}
	w := &world{T: t, db: db, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), instances: map[string]vessel.Instance{
		"dependencies": {Vessel: v1, Allowance: time.Hour, Check: "npm test", Text: "keep packages new"},
		"app":          {Vessel: v1, Allowance: time.Hour, Needs: []string{"macos"}},
	}}
	w.restart()
	return w
}

// restart is what a new start of the server does.
func (w *world) restart() {
	w.Flume = New(Config{
		Store: w.db, Projects: w, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }, RaiseEvery: unit.RaiseEvery,
		Types: fstest.MapFS{"maintenance@1.md": {Data: []byte("---\noutputs:\n  pull_request: needs_decision\n---\nthe rules\n")},
			"triage@1.md": {Data: []byte("---\noutputs:\n  route: needs_decision\n---\nsort ideas\n")}},
	})
}

func key(instance, subject string) unit.Key {
	return unit.Key{Vessel: "maintenance", Project: "tiro", Instance: instance, Subject: subject}
}

func (w *world) submit(k unit.Key, p unit.Priority) {
	w.Helper()
	w.now = w.now.Add(time.Second)
	u := unit.New(unit.Submission{Key: k, Message: "update it", Priority: p, TriggerName: "scan", TriggeredBy: "me", TriggeredAt: w.now}, w.now)
	if err := w.db.Change(w.Context(), k, func(*unit.Unit) (*unit.Unit, string, error) { return &u, "", nil }); err != nil {
		w.Fatal(err)
	}
}

// step does something to a unit that another part of the program will do.
func (w *world) step(k unit.Key, do func(u *unit.Unit) error) {
	w.Helper()
	if err := w.change(w.Context(), k, func(u *unit.Unit) (string, error) { return "a step", do(u) }); err != nil {
		w.Fatal(err)
	}
}

// sync reports as a node and checks which subjects it should work on.
func (w *world) sync(node string, report api.Report, want ...string) []api.Work {
	w.Helper()
	plan, err := w.Sync(w.Context(), node, report)
	if err != nil {
		w.Fatal(err)
	}
	var got []string
	for _, one := range plan.Work {
		got = append(got, one.Key.Subject)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.Errorf("%s should work on %v, got %v", node, want, got)
	}
	return plan.Work
}

func (w *world) waiting(k unit.Key, want string) {
	w.Helper()
	all, err := w.Units(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	for _, u := range all {
		if u.Key == k {
			if u.Waits != want {
				w.Errorf("%s waits for %q, want %q", k, u.Waits, want)
			}
			return
		}
	}
	w.Errorf("%s is not there", k)
}

var linux, mac = []string{"linux"}, []string{"macos"}

func TestNodesTakeTheirTurns(t *testing.T) {
	w := newWorld(t)
	w.submit(key("dependencies", "a"), unit.Low)
	w.submit(key("dependencies", "b"), unit.High)
	w.submit(key("app", "c"), unit.Critical)
	w.waiting(key("dependencies", "a"), "no node is there")
	w.waiting(key("app", "c"), "no node is there that has macos")

	w.sync("tower", api.Report{Has: linux}) // has no room
	work := w.sync("tower", api.Report{Capacity: 1, Has: linux}, "b")
	w.sync("tower", api.Report{Capacity: 1, Has: linux}, "b") // the same again
	w.waiting(key("dependencies", "a"), "")
	w.waiting(key("app", "c"), "no node is there that has macos")
	w.sync("mini", api.Report{Capacity: 1, Has: mac}, "c")
	w.sync("mini", api.Report{Capacity: 2, Has: mac}, "a", "c")
	w.sync("tower", api.Report{Capacity: 5, Has: linux}, "b")

	one := work[0]
	if one.Run.Run != 1 || one.Repo != "origin" || one.Branch != key("dependencies", "b").Branch(1) || one.Allowance != 60 || one.Check != "npm test" {
		t.Errorf("got %+v", one)
	}
	for _, part := range []string{"the rules", "keep packages new", "update it", "about 60 minutes", `which is "npm test"`, "start no review of your own", one.Branch, one.Key.String()} {
		if !strings.Contains(one.Task, part) {
			t.Errorf("the task does not have %q:\n%s", part, one.Task)
		}
	}
	if !strings.Contains(one.Update, "update it") || strings.Contains(one.Update, "the rules") {
		t.Errorf("the update is not only what is new:\n%s", one.Update)
	}
}

func TestEndedRuns(t *testing.T) {
	w := newWorld(t)
	k := key("dependencies", "a")
	w.submit(k, unit.Low)
	w.sync("tower", api.Report{Capacity: 1}, "a")
	ended := func(run int, reason string) api.Report {
		return api.Report{Capacity: 1, Ended: []api.Ended{{Run: api.Run{Key: k, Run: run}, Reason: reason}, {Run: api.Run{Key: key("app", "never"), Run: 1}}}}
	}
	w.sync("mini", ended(1, "not its unit"))
	w.sync("tower", ended(0, "an old run"), "a")
	w.sync("tower", ended(1, "it crashed"))
	w.sync("tower", ended(1, "said twice"))
	units, err := w.Units(t.Context(), unit.Failed)
	if err != nil || len(units) != 1 || units[0].Detail != "it crashed" {
		t.Fatalf("got %+v, %v", units, err)
	}

	if err := w.Retry(t.Context(), k, "mind the gap", "me"); err != nil {
		t.Fatal(err)
	}
	if err := w.Retry(t.Context(), k, "", "me"); !errors.Is(err, unit.ErrStatus) {
		t.Errorf("a second retry: %v", err)
	}
	if err := w.Retry(t.Context(), key("app", "never"), "", "me"); !errors.Is(err, ErrUnknown) {
		t.Errorf("no such unit: %v", err)
	}
	// It goes back to its node, and not to one that asks first.
	w.sync("mini", api.Report{Capacity: 1})
	again := w.sync("tower", api.Report{Capacity: 1}, "a")
	if again[0].Run.Run != 2 || again[0].Branch != k.Branch(1) || !strings.Contains(again[0].Update, "mind the gap") {
		t.Errorf("got %+v", again)
	}
}

// TestWhatIsFinished: a node may only remove what this server knows to be over.
func TestWhatIsFinished(t *testing.T) {
	w := newWorld(t)
	k, gone := key("dependencies", "a"), key("dependencies", "gone")
	w.submit(k, unit.Low)
	w.sync("mini", api.Report{Capacity: 1}, "a")
	first, lost, second := k.Branch(1), gone.Branch(1), k.Branch(2)
	finished := func(want ...string) {
		t.Helper()
		plan, err := w.Sync(t.Context(), "mini", api.Report{Holds: []string{first, lost, second}})
		if err != nil || !slices.Equal(plan.Finished, want) {
			t.Errorf("finished are %v, want %v: %v", plan.Finished, want, err)
		}
	}
	if plan, err := w.Sync(t.Context(), "mini", api.Report{}); err != nil || plan.Finished == nil {
		t.Errorf("the node cannot tell that it may ask: %v", err)
	}
	finished() // it is running
	w.step(k, func(u *unit.Unit) error { return u.Fail(w.now) })
	finished()
	// A second run goes on in the first branch. What this node has of another
	// one is from before the server lost its store.
	w.step(k, func(u *unit.Unit) error { return u.Retry("", w.now) })
	w.sync("mini", api.Report{Capacity: 1}, "a")
	w.step(k, func(u *unit.Unit) error { return u.Fail(w.now) })
	w.step(k, func(u *unit.Unit) error { return u.Drop(w.now) })
	finished(first)
	w.step(k, func(u *unit.Unit) error {
		_, err := u.Receive(unit.Submission{Key: k, Message: "more"}, w.now)
		return err
	})
	finished()
	w.sync("mini", api.Report{Capacity: 1}, "a")
	finished()
}

func TestANodeThatGoesAway(t *testing.T) {
	w := newWorld(t)
	asked, works := key("dependencies", "a"), key("dependencies", "b")
	w.submit(asked, unit.Low)
	w.submit(works, unit.Low)
	w.sync("tower", api.Report{Capacity: 2}, "a", "b")
	first := api.Run{Key: asked, Run: 1}
	if err := w.Ask(t.Context(), "mini", api.Asked{Run: first, Question: "not its unit"}); !errors.Is(err, unit.ErrOldRun) {
		t.Errorf("another node's question: %v", err)
	}
	if err := w.Ask(t.Context(), "tower", api.Asked{Run: first, Question: "MIT or GPL?"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Done(t.Context(), "tower", first); !errors.Is(err, unit.ErrOldRun) {
		t.Errorf("done after a question: %v", err)
	}
	w.step(asked, func(u *unit.Unit) error { return u.Answer("yes", w.now) })

	// A restarted server gives the node time to report.
	w.restart()
	w.sync("mini", api.Report{Capacity: 1})
	w.waiting(asked, "waits to hear from tower")
	w.waiting(works, "waits to hear from tower")
	if err := w.Retry(t.Context(), works, "", "me"); !errors.Is(err, unit.ErrStatus) {
		t.Errorf("its node may still have it: %v", err)
	}
	w.sync("tower", api.Report{Capacity: 1}, "b")
	w.waiting(asked, "waits for its turn on tower")
	w.waiting(works, "")

	// After that, another node takes over what is queued.
	w.now = w.now.Add(quiet)
	w.sync("mini", api.Report{Capacity: 2}, "a")
	w.waiting(works, "nothing heard from tower; flume retry gives it to another node")
	if err := w.Retry(t.Context(), works, "", "me"); err != nil {
		t.Fatal(err)
	}
	w.sync("mini", api.Report{Capacity: 2}, "a", "b")
	w.sync("tower", api.Report{Capacity: 2, Ended: []api.Ended{{Run: api.Run{Key: works, Run: 1}, Reason: "back again"}}})
	w.sync("mini", api.Report{Capacity: 2}, "a", "b")
}

// TestANodeThatTakesNothing still reports, and so must not keep its units.
func TestANodeThatTakesNothing(t *testing.T) {
	w := newWorld(t)
	k := key("dependencies", "a")
	w.submit(k, unit.Low)
	w.sync("tower", api.Report{Capacity: 1}, "a")
	w.step(k, func(u *unit.Unit) error { return u.Fail(w.now) })
	if err := w.Retry(t.Context(), k, "", "me"); err != nil {
		t.Fatal(err)
	}
	w.sync("mini", api.Report{Capacity: 1})
	w.sync("tower", api.Report{})
	w.sync("mini", api.Report{Capacity: 1}, "a")
}

// TestARunKeepsWhatItWasGiven, whatever changes before it ends.
func TestARunKeepsWhatItWasGiven(t *testing.T) {
	w := newWorld(t)
	k := key("dependencies", "a")
	w.submit(k, unit.Low)
	w.sync("tower", api.Report{Capacity: 1}, "a")
	w.step(k, func(u *unit.Unit) error {
		next := u.Submission
		next.Message = "a newer message"
		_, err := u.Receive(next, w.now)
		return err
	})
	i := w.instances["dependencies"]
	i.Allowance = time.Minute
	w.instances["dependencies"] = i
	for _, broken := range []bool{false, true} {
		if broken {
			delete(w.instances, "dependencies")
		}
		got := w.sync("tower", api.Report{Capacity: 1}, "a")[0]
		if got.Allowance != 60 || strings.Contains(got.Task+got.Update, "a newer message") {
			t.Errorf("the run changed: %+v", got)
		}
	}
	w.instances["dependencies"] = i
	if err := w.Done(t.Context(), "tower", api.Run{Key: k, Run: 1}); err != nil {
		t.Fatal(err)
	}
	if got := w.sync("tower", api.Report{Capacity: 1}, "a")[0]; got.Run.Run != 2 || got.Allowance != 1 || !strings.Contains(got.Update, "a newer message") {
		t.Errorf("the next run: %+v", got)
	}
}

func TestAnInstanceThatChanges(t *testing.T) {
	w := newWorld(t)
	k := key("dependencies", "a")
	w.submit(k, unit.Low)
	good := w.instances["dependencies"]
	for want, change := range map[string]func(*vessel.Instance){
		"its vessel instance is paused":               func(i *vessel.Instance) { i.Paused = true },
		"there is no such vessel type: maintenance@2": func(i *vessel.Instance) { i.Vessel.Version = 2 },
		"unknown vessel instance dependencies":        nil,
	} {
		if i := good; change == nil {
			delete(w.instances, "dependencies")
		} else {
			change(&i)
			w.instances["dependencies"] = i
		}
		w.sync("tower", api.Report{Capacity: 1})
		w.waiting(k, want)
		if paused := strings.Contains(want, "paused"); (w.Check(t.Context(), k) == nil) != paused {
			t.Errorf("%s: only a paused instance still takes units in", want)
		}
	}

	// A running unit goes on without its instance, but no new agent can start.
	w.instances["dependencies"] = good
	w.sync("tower", api.Report{Capacity: 1}, "a")
	delete(w.instances, "dependencies")
	if work := w.sync("tower", api.Report{Capacity: 1}, "a"); work[0].Task != "" {
		t.Errorf("got a task without the instance: %s", work[0].Task)
	}
}

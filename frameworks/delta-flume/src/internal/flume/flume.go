// Package flume does the work that delta hands it: it gives every queued unit
// to a node, and keeps track of what the nodes make of it.
package flume

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// Store keeps the units. See store.DB.
type Store interface {
	Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error
	Units(ctx context.Context, statuses ...unit.Status) ([]unit.Unit, error)
	// Unit returns nil when there is none with the key.
	Unit(ctx context.Context, key unit.Key) (*unit.Unit, error)
}

// Projects reads the vessel instances. See project.Projects.
type Projects interface {
	// Find may wait for the project's origin, and Instance never does.
	Find(ctx context.Context, key unit.Key) (vessel.Instance, error)
	Instance(ctx context.Context, key unit.Key) (vessel.Instance, error)
	// Instances returns every one it can read, whatever the error.
	Instances(ctx context.Context) ([]project.Instance, error)
	List(ctx context.Context) ([]project.Project, error)
}

// Config is what a Flume works with.
type Config struct {
	Store    Store
	Projects Projects
	// Types has the vessel types. See vessels.Files.
	Types fs.FS
	Log   *slog.Logger
	Now   func() time.Time
	// Services carry out decisions about the outputs of a kind. A human can
	// decide at once on those that no service watches.
	Services map[string]Service
	// RaiseEvery is how long a unit waits for each step up in the queue.
	RaiseEvery time.Duration
}

// Flume gives units to nodes.
type Flume struct {
	Config
	began time.Time

	// mu makes the nodes take their turns, so that two never get one unit.
	mu    sync.Mutex
	nodes map[string]node

	checks checks
}

// node is what a node said about itself last.
type node struct {
	seen     time.Time
	capacity int
	has      []string
}

// New returns a Flume that has not heard from any node yet.
func New(c Config) *Flume {
	return &Flume{Config: c, began: c.Now(), nodes: map[string]node{}, checks: checks{}}
}

// quiet is after how long without a report a node counts as gone.
const quiet = 2 * time.Minute

// Check returns nil when there is a vessel instance that can take the key.
func (f *Flume) Check(ctx context.Context, key unit.Key) error {
	i, err := f.Projects.Find(ctx, key)
	if err == nil {
		_, err = vessel.ReadType(f.Types, i.Vessel)
	}
	return err
}

// Sync takes a node's report and answers with the work it should be doing.
func (f *Flume) Sync(ctx context.Context, name string, report api.Report) (plan api.Plan, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodes[name] = node{f.Now(), report.Capacity, report.Has}
	for _, e := range report.Ended {
		if err := f.ended(ctx, name, e); err != nil {
			return plan, err
		}
	}
	unfinished, err := f.Store.Units(ctx, unit.Unfinished...)
	if err != nil {
		return plan, err
	}
	plan.Unfinished = make([]string, len(unfinished))
	var mine, queue []unit.Unit
	for i, u := range unfinished {
		plan.Unfinished[i] = u.Branch
		switch {
		case u.Status == unit.Queued:
			queue = append(queue, u)
		case u.Status == unit.Running && u.RoutedTo == name:
			mine = append(mine, u)
		}
	}
	if plan.Finished, err = f.finished(ctx, report.Holds, plan.Unfinished); err != nil {
		return plan, err
	}
	unit.SortQueue(queue, f.Now(), f.RaiseEvery)
	for _, u := range queue {
		if len(mine) >= report.Capacity {
			break
		}
		how, waits := f.plan(ctx, u)
		if waits != "" || !fits(how.Needs, report.Has) {
			continue
		}
		if to := f.keptFor(u, how.Needs); to != "" && to != name {
			continue
		}
		started, err := f.start(ctx, u.Key, name, unit.Terms{
			VesselVersion: how.Vessel.Version, Allowance: int(how.Allowance / time.Minute),
		})
		if err != nil {
			return plan, err
		}
		if started != nil {
			mine = append(mine, *started)
		}
	}
	plan.Work, err = f.work(ctx, mine)
	return plan, err
}

// finished are the branches whose units have landed, are closed, or went on with
// new work on another branch since. A branch that no unit here ever had is not
// one of them: this server may have lost it, and the node has the only copy.
func (f *Flume) finished(ctx context.Context, held, unfinished []string) ([]string, error) {
	over := []string{}
	held = slices.DeleteFunc(slices.Clone(held), func(branch string) bool { return slices.Contains(unfinished, branch) })
	if len(held) == 0 {
		return over, nil
	}
	all, err := f.Store.Units(ctx)
	for _, u := range all {
		for run := 1; run <= u.Run; run++ {
			if branch := u.Key.Branch(run); slices.Contains(held, branch) {
				over = append(over, branch)
			}
		}
	}
	return over, err
}

// ended records that a run stopped early. A unit that has moved on since is
// left as it is.
func (f *Flume) ended(ctx context.Context, node string, e api.Ended) error {
	err := f.inRun(ctx, node, e.Run, func(u *unit.Unit) (string, error) { return e.Reason, u.Fail(f.Now()) })
	if errors.Is(err, unit.ErrOldRun) || errors.Is(err, ErrUnknown) {
		return nil
	}
	return err
}

// Done takes in that a run's agent is finished.
func (f *Flume) Done(ctx context.Context, node string, run api.Run) error {
	return f.inRun(ctx, node, run, func(u *unit.Unit) (string, error) {
		if err := u.Done(f.Now()); err != nil {
			return "", err
		}
		for _, o := range u.With(unit.Waiting) {
			// There are no checks to wait for where no service watches.
			if _, watched := f.Services[o.Kind].(Watched); !watched {
				if err := u.Present(o.URL, "", "", false, f.Now()); err != nil {
					return "", err
				}
			}
		}
		return "the agent is done", nil
	})
}

// HandIn records an output of a run.
func (f *Flume) HandIn(ctx context.Context, node string, o api.HandedIn) error {
	if s, ok := f.Services[o.Kind].(Watched); ok {
		// A human accepts it as the project's, and with their own login.
		repo, err := f.repo(ctx, o.Key.Project)
		if err != nil {
			return err
		}
		if belongs, err := s.Belongs(ctx, repo, o.URL); err != nil {
			return err
		} else if !belongs {
			return fmt.Errorf("%w: %s", ErrForeign, o.URL)
		}
	}
	if o.Kind == output.Route {
		if err := f.checkRoute(ctx, o.Route); err != nil {
			return err
		}
	}
	return f.inRun(ctx, node, o.Run, func(u *unit.Unit) (string, error) {
		rules, err := vessel.ReadType(f.Types, vessel.Ref{Type: u.Key.Vessel, Version: u.VesselVersion})
		if err != nil {
			return "", err
		}
		decision, ok := rules.Outputs[o.Kind]
		if !ok {
			return "", fmt.Errorf("%w: %s has no output %q", ErrKind, rules.Ref, o.Kind)
		}
		if o.Kind == output.Route {
			return "proposed " + o.Route.Key.String(), u.Propose(o.Kind, o.Route, f.Now())
		}
		return "handed in " + o.URL, u.HandIn(o.Kind, o.URL, decision == vessel.NeedsDecision, f.Now())
	})
}

// ErrForeign: the output belongs to another project than the unit.
var ErrForeign = errors.New("not an output of this project")

func (f *Flume) repo(ctx context.Context, name string) (string, error) {
	all, err := f.Projects.List(ctx)
	for _, p := range all {
		if p.Name == name {
			return p.Repo, err
		}
	}
	return "", err
}

// ErrKind: the vessel type has no output of this kind.
var ErrKind = errors.New("not an output of this vessel")

// Ask takes in a question that ends a run.
func (f *Flume) Ask(ctx context.Context, node string, asked api.Asked) error {
	return f.inRun(ctx, node, asked.Run, func(u *unit.Unit) (string, error) { return asked.Question, u.Ask(f.Now()) })
}

// inRun changes a unit for the run it is in, and refuses any other run.
func (f *Flume) inRun(ctx context.Context, node string, run api.Run, step func(*unit.Unit) (detail string, err error)) error {
	return f.change(ctx, run.Key, func(u *unit.Unit) (string, error) {
		if err := u.In(run.Run); err != nil {
			return "", err
		}
		if u.RoutedTo != node {
			return "", fmt.Errorf("%s: %w", run.Key, unit.ErrOldRun)
		}
		return step(u)
	})
}

// start gives a queued unit to a node. It returns nil when the unit left the
// queue meanwhile.
func (f *Flume) start(ctx context.Context, key unit.Key, node string, terms unit.Terms) (started *unit.Unit, err error) {
	err = f.change(ctx, key, func(u *unit.Unit) (string, error) {
		if u.Status != unit.Queued {
			return "", errLeft
		}
		started = u
		return "started on " + node, u.Start(node, terms, f.Now())
	})
	if errors.Is(err, errLeft) {
		return nil, nil
	}
	return started, err
}

var errLeft = errors.New("the unit left the queue")

// Retry queues a failed unit again, or a running one whose node is gone. The
// note goes to its agent.
func (f *Flume) Retry(ctx context.Context, key unit.Key, note, by string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.change(ctx, key, func(u *unit.Unit) (string, error) {
		if u.Status == unit.Running && f.gone(u.RoutedTo) {
			// If its node comes back, it learns that this run is over.
			if err := u.Fail(f.Now()); err != nil || u.Status == unit.Queued {
				return "retried by " + by, err
			}
		}
		return "retried by " + by, u.Retry(note, f.Now())
	})
}

// ErrUnknown: there is no unit with this key.
var ErrUnknown = errors.New("there is no such unit")

// change moves a unit that exists one step on, and logs it.
func (f *Flume) change(ctx context.Context, key unit.Key, step func(*unit.Unit) (detail string, err error)) error {
	var now unit.Status
	var detail string
	err := f.Store.Change(ctx, key, func(u *unit.Unit) (*unit.Unit, string, error) {
		if u == nil {
			return nil, "", fmt.Errorf("%w: %s", ErrUnknown, key)
		}
		var err error
		if detail, err = step(u); err != nil {
			return nil, "", err
		}
		now = u.Status
		return u, detail, nil
	})
	if err == nil {
		f.Log.Info(string(now), "key", key.String(), "detail", detail)
	}
	return err
}

// Units returns the units with any of the statuses, or all of them, and what
// each one waits for.
func (f *Flume) Units(ctx context.Context, statuses ...unit.Status) ([]api.Unit, error) {
	units, err := f.Store.Units(ctx, statuses...)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	all := make([]api.Unit, len(units))
	for i, u := range units {
		all[i] = api.Unit{Unit: u, Waits: f.waits(ctx, u)}
	}
	return all, nil
}

// waits says what keeps a unit from going on, or "" when nothing unusual does.
func (f *Flume) waits(ctx context.Context, u unit.Unit) string {
	switch u.Status {
	case unit.InReview:
		for _, o := range u.Outputs {
			switch {
			case o.Decision == unit.Waiting && !o.Ready:
				return "waits for the checks of " + o.URL
			case o.Decision == unit.Waiting:
				if o.Problem != "" {
					return "waits for your decision on " + o.URL + ", which is not in order: " + strings.Join(strings.Fields(o.Problem), " ")
				}
				return "waits for your decision on " + o.URL
			}
		}
	case unit.Running:
		switch {
		case f.gone(u.RoutedTo):
			return "nothing heard from " + u.RoutedTo + "; flume retry gives it to another node"
		case !f.alive(u.RoutedTo):
			return "waits to hear from " + u.RoutedTo
		}
	case unit.Queued:
		plan, waits := f.plan(ctx, u)
		if waits != "" {
			return waits
		}
		if to := f.keptFor(u, plan.Needs); to != "" {
			if !f.alive(to) {
				return "waits to hear from " + to
			}
			return "waits for its turn on " + to
		}
		for name, n := range f.nodes {
			if f.alive(name) && n.capacity > 0 && fits(plan.Needs, n.has) {
				return ""
			}
		}
		if len(plan.Needs) > 0 {
			return "no node is there that has " + strings.Join(plan.Needs, ", ")
		}
		return "no node is there"
	}
	return ""
}

// plan reads how to do a queued unit, or says why it cannot start now.
func (f *Flume) plan(ctx context.Context, u unit.Unit) (i vessel.Instance, waits string) {
	i, err := f.Projects.Instance(ctx, u.Key)
	if err == nil {
		_, err = vessel.ReadType(f.Types, i.Vessel)
	}
	switch {
	case err != nil:
		return i, err.Error()
	case i.Paused:
		return i, "its vessel instance is paused"
	}
	return i, ""
}

// keptFor is the node that a unit goes back to, because its agent's session
// and work are there. It is "" when any node will do: the unit is new, or its
// node is gone, takes no work or no longer fits.
func (f *Flume) keptFor(u unit.Unit, needs []string) string {
	n, known := f.nodes[u.RoutedTo]
	switch {
	case u.RoutedTo == "" || f.gone(u.RoutedTo):
		return ""
	case known && (n.capacity == 0 || !fits(needs, n.has)):
		return ""
	}
	return u.RoutedTo
}

// alive says whether a node has reported lately, and gone whether it should
// have and did not. A server that has just started knows neither.
func (f *Flume) alive(node string) bool {
	n, known := f.nodes[node]
	return known && f.Now().Sub(n.seen) < quiet
}

func (f *Flume) gone(node string) bool {
	return !f.alive(node) && f.Now().Sub(f.began) >= quiet
}

// fits reports whether a machine has everything that is needed.
func fits(needs, has []string) bool {
	return !slices.ContainsFunc(needs, func(need string) bool { return !slices.Contains(has, need) })
}

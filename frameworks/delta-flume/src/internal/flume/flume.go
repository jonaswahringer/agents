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
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// Store keeps the units. See store.DB.
type Store interface {
	Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error
	Units(ctx context.Context, statuses ...unit.Status) ([]unit.Unit, error)
}

// Projects reads the vessel instances. See project.Projects.
type Projects interface {
	// Find may wait for the project's origin, and Instance never does.
	Find(ctx context.Context, key unit.Key) (vessel.Instance, error)
	Instance(ctx context.Context, key unit.Key) (vessel.Instance, error)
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
}

// node is what a node said about itself last.
type node struct {
	seen time.Time
	has  []string
}

// New returns a Flume that has not heard from any node yet.
func New(c Config) *Flume {
	return &Flume{Config: c, began: c.Now(), nodes: map[string]node{}}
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
func (f *Flume) Sync(ctx context.Context, name string, report api.Report) ([]api.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodes[name] = node{f.Now(), report.Has}
	for _, e := range report.Ended {
		if err := f.ended(ctx, name, e); err != nil {
			return nil, err
		}
	}
	active, err := f.Store.Units(ctx, unit.Running, unit.Queued)
	if err != nil {
		return nil, err
	}
	var mine, queue []unit.Unit
	for _, u := range active {
		switch {
		case u.Status == unit.Queued:
			queue = append(queue, u)
		case u.RoutedTo == name:
			mine = append(mine, u)
		}
	}
	unit.SortQueue(queue, f.Now(), f.RaiseEvery)
	for _, u := range queue {
		if len(mine) >= report.Capacity {
			break
		}
		plan, waits := f.plan(ctx, u)
		if waits != "" || !fits(plan.Needs, report.Has) {
			continue
		}
		if to, _ := f.keptFor(u, plan.Needs); to != "" && to != name {
			continue
		}
		started, err := f.start(ctx, u.Key, name, plan.Vessel.Version)
		if err != nil {
			return nil, err
		}
		if started != nil {
			mine = append(mine, *started)
		}
	}
	return f.work(ctx, mine)
}

// ended records that a run stopped early. A unit that has moved on since is
// left as it is.
func (f *Flume) ended(ctx context.Context, node string, e api.Ended) error {
	err := f.change(ctx, e.Key, func(u *unit.Unit) (string, error) {
		if err := u.In(e.Run); err != nil {
			return "", err
		}
		if u.RoutedTo != node {
			return "", fmt.Errorf("%s: %w", e.Key, unit.ErrOldRun)
		}
		return e.Reason, u.Fail(f.Now())
	})
	if errors.Is(err, unit.ErrOldRun) || errors.Is(err, ErrUnknown) {
		return nil
	}
	return err
}

// start gives a queued unit to a node. It returns nil when the unit left the
// queue meanwhile.
func (f *Flume) start(ctx context.Context, key unit.Key, node string, version int) (started *unit.Unit, err error) {
	err = f.change(ctx, key, func(u *unit.Unit) (string, error) {
		if u.Status != unit.Queued {
			return "", errLeft
		}
		started = u
		return "started on " + node, u.Start(node, version, f.Now())
	})
	if errors.Is(err, errLeft) {
		return nil, nil
	}
	return started, err
}

var errLeft = errors.New("the unit left the queue")

// Retry queues a failed unit again. The note goes to its agent.
func (f *Flume) Retry(ctx context.Context, key unit.Key, note, by string) error {
	return f.change(ctx, key, func(u *unit.Unit) (string, error) {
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
	case unit.Running:
		if !f.alive(u.RoutedTo) {
			return "nothing heard from " + u.RoutedTo
		}
	case unit.Queued:
		plan, waits := f.plan(ctx, u)
		if waits != "" {
			return waits
		}
		if _, waits := f.keptFor(u, plan.Needs); waits != "" {
			return waits
		}
		for name, n := range f.nodes {
			if f.alive(name) && fits(plan.Needs, n.has) {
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
// and work are there, and what the unit waits for if that node is away. It is
// "" when any node will do: the unit is new, or its node is gone or no longer
// fits.
func (f *Flume) keptFor(u unit.Unit, needs []string) (node, waits string) {
	if u.RoutedTo == "" {
		return "", ""
	}
	n, known := f.nodes[u.RoutedTo]
	switch {
	case !known && f.Now().Sub(f.began) < quiet: // the server has just started
		return u.RoutedTo, "waits to hear from " + u.RoutedTo
	case !f.alive(u.RoutedTo) || !fits(needs, n.has):
		return "", ""
	}
	return u.RoutedTo, ""
}

func (f *Flume) alive(node string) bool {
	n, known := f.nodes[node]
	return known && f.Now().Sub(n.seen) < quiet
}

// fits reports whether a machine has everything that is needed.
func fits(needs, has []string) bool {
	return !slices.ContainsFunc(needs, func(need string) bool { return !slices.Contains(has, need) })
}

package flume

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Service knows how an output is doing where it is, such as a pull request on
// GitHub.
type Service interface {
	Status(ctx context.Context, url string) (output.Status, error)
}

// checks is what is known about the outputs that wait, by address.
type checks map[string]*check

type check struct {
	version string
	// since is when this version was first seen, and next when to look again.
	since, next time.Time
}

const (
	// settle is how long an output without any check is given to get one.
	settle = 2 * time.Minute
	// patience is how long its checks may run.
	patience = 2 * time.Hour
	// later is how long until an output that waits for a human is looked at
	// again. It can still break, or be decided on over there.
	later = 5 * time.Minute
)

// KeepChecking looks after the outputs that wait for a decision until ctx
// ends. A human gets to see one only when its checks are through, and an agent
// gets a broken one back.
func (f *Flume) KeepChecking(ctx context.Context, every time.Duration) {
	for {
		if err := f.check(ctx); err != nil && ctx.Err() == nil {
			f.Log.Warn("cannot check every output", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (f *Flume) check(ctx context.Context) error {
	units, err := f.Store.Units(ctx, unit.InReview, unit.Queued, unit.Running, unit.InputRequired, unit.Failed)
	if err != nil {
		return err
	}
	waiting := map[string]bool{}
	var failed []error
	for _, u := range units {
		for _, o := range u.Outputs {
			if o.Decision != unit.Waiting {
				continue
			}
			waiting[o.URL] = true
			if err := f.checkOne(ctx, u, o); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", o.URL, err))
			}
		}
	}
	for url := range f.checks {
		if !waiting[url] {
			delete(f.checks, url)
		}
	}
	return errors.Join(failed...)
}

func (f *Flume) checkOne(ctx context.Context, u unit.Unit, o unit.Output) error {
	service := f.Services[o.Kind]
	if service == nil {
		if o.Ready || u.Status != unit.InReview {
			return nil
		}
		return f.present(ctx, u.Key, o, output.Status{})
	}
	now := f.Now()
	known := f.checks[o.URL]
	if known != nil && now.Before(known.next) && o.Ready {
		return nil
	}
	s, err := service.Status(ctx, o.URL)
	if err != nil {
		return err
	}
	if known == nil || known.version != s.Version {
		known = &check{version: s.Version, since: now}
		f.checks[o.URL] = known
	}
	known.next = now.Add(later)
	waited := now.Sub(known.since)

	switch s.State {
	case output.Accepted:
		return f.change(ctx, u.Key, func(u *unit.Unit) (string, error) { return "accepted: " + o.URL, u.Accept(o.URL, f.Now()) })
	case output.TurnedDown:
		return f.change(ctx, u.Key, func(u *unit.Unit) (string, error) { return "turned down: " + o.URL, u.TurnDown(o.URL, f.Now()) })
	}
	if u.Status != unit.InReview {
		return nil // its agent is not finished with it
	}
	switch s.State {
	case output.Good:
		if s.Checked || waited >= settle || o.Ready {
			return f.present(ctx, u.Key, o, s)
		}
	case output.Pending:
		if waited >= patience {
			s.Problem = "Its checks have been running for more than two hours."
			return f.present(ctx, u.Key, o, s)
		}
	case output.Broken:
		if u.Returned >= unit.MaxReturns {
			return f.present(ctx, u.Key, o, s)
		}
		note := fmt.Sprintf("What you handed in at %s is not ready for a human yet. Repair it on the same branch and hand it in again.\n\n%s", o.URL, s.Problem)
		return f.change(ctx, u.Key, func(u *unit.Unit) (string, error) {
			return "back to its agent: " + s.Problem, u.Return(note, f.Now())
		})
	}
	return nil
}

// present lets a human decide on an output as it is now.
func (f *Flume) present(ctx context.Context, key unit.Key, o unit.Output, s output.Status) error {
	if o.Ready && o.Version == s.Version && o.Problem == s.Problem {
		return nil
	}
	return f.change(ctx, key, func(u *unit.Unit) (string, error) {
		detail := "ready for a decision: " + o.URL
		if s.Problem != "" {
			detail = "needs a decision, and is not in order: " + s.Problem
		}
		return detail, u.Present(o.URL, s.Version, s.Problem, f.Now())
	})
}

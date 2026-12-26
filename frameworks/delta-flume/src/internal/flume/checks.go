package flume

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Service carries out what a human decides about the outputs of one kind.
type Service interface {
	// Accept puts an output into use, such as by merging it, and refuses when
	// it is no longer the version that the human saw. TurnDown closes it.
	Accept(ctx context.Context, o unit.Output) error
	TurnDown(ctx context.Context, o unit.Output) error
}

// Watched is a Service that knows how an output is doing where it is, such as a
// pull request on GitHub.
type Watched interface {
	Service
	Status(ctx context.Context, url string) (output.Status, error)
	// Explain says all it can about what is wrong with a broken output, for
	// its agent. It takes many requests, so it is asked only when needed.
	Explain(ctx context.Context, url string) (string, error)
	// Belongs says whether an output is one of a project's, by the address
	// that the project is cloned from.
	Belongs(ctx context.Context, origin, url string) (bool, error)
}

// Missing takes the place of a Watched service that this machine does not have. A human
// hears of the outputs after a while, and that nobody could check them.
type Missing struct{ Why error }

func (m Missing) Status(context.Context, string) (s output.Status, err error) { return s, m.Why }
func (m Missing) Explain(context.Context, string) (string, error)             { return "", m.Why }
func (m Missing) Accept(context.Context, unit.Output) error                   { return m.Why }
func (m Missing) TurnDown(context.Context, unit.Output) error                 { return m.Why }
func (m Missing) Belongs(context.Context, string, string) (bool, error)       { return true, nil }

// checks is what is known about the outputs that wait, by address.
type checks map[string]*check

type check struct {
	version string
	run     int
	// since is when this version was first seen in this run of its unit, and
	// next when to look again.
	since, next time.Time
	// away is since when the service has not answered.
	away time.Time
	// problem is the short one that a human has been shown.
	problem string
}

const (
	// settle is how long a version is left alone after its agent is done with
	// it. Its checks do not all start at once, and for a moment the service can
	// still show the version before.
	settle = 2 * time.Minute
	// patience is how long its checks may run, or the service may be away.
	patience = 2 * time.Hour
	// later is how long until an output is looked at again that waits for a
	// human or its agent. It can still break, or be decided on over there.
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
	units, err := f.Store.Units(ctx, unit.Unfinished...)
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
	inReview := u.Status == unit.InReview
	service, ok := f.Services[o.Kind].(Watched)
	if !ok {
		if !inReview || o.Ready {
			return nil
		}
		return f.present(ctx, u, o, "", "", false)
	}
	now, known := f.Now(), f.checks[o.URL]
	if known == nil {
		known = &check{since: now}
		f.checks[o.URL] = known
	}
	if now.Before(known.next) && (o.Ready || !inReview) {
		return nil
	}
	known.next = now.Add(later)
	s, err := service.Status(ctx, o.URL)
	if err != nil {
		if known.away.IsZero() {
			known.away = now
		}
		if inReview && now.Sub(known.away) >= patience {
			// The error itself can be worded differently each time, and a human
			// should hear of it once. The log has it.
			err = errors.Join(err, f.present(ctx, u, o, o.Version, "Nobody has been able to ask how it is doing for two hours. The server's log says why.", false))
		}
		return err
	}
	known.away = time.Time{}
	if known.version != s.Version || known.run != u.Run {
		known.version, known.run, known.since, known.problem = s.Version, u.Run, now, ""
	}
	waited := now.Sub(known.since)

	switch {
	case s.State == output.Accepted:
		return f.change(ctx, u.Key, func(u *unit.Unit) (string, error) { return "accepted: " + o.URL, u.Accept(o.URL, f.Now()) })
	case s.State == output.TurnedDown:
		return f.change(ctx, u.Key, func(u *unit.Unit) (string, error) { return "turned down: " + o.URL, u.TurnDown(o.URL, f.Now()) })
	case !inReview:
		return nil // its agent is not finished with it
	case o.Ready && o.Version != s.Version:
		// Someone has pushed to it. What the human was shown is gone.
		return f.onOutput(ctx, u, o, func(u *unit.Unit) (string, error) {
			return "there is a new version of " + o.URL, u.Withdraw(o.URL, f.Now())
		})
	case s.State == output.Good && waited >= settle:
		return f.present(ctx, u, o, s.Version, "", s.Unchecked)
	case s.State == output.Pending && waited >= patience && !o.Ready:
		return f.present(ctx, u, o, s.Version, "Its checks have been running for more than two hours.", false)
	case s.State == output.Broken && waited >= settle:
		return f.broken(ctx, u, o, s, known, service)
	}
	return nil
}

// broken gives an output back to its agent, or to a human when the agent has
// had its chances.
func (f *Flume) broken(ctx context.Context, u unit.Unit, o unit.Output, s output.Status, known *check, service Watched) error {
	last := u.Returned >= unit.MaxReturns
	if last && o.Ready && known.problem == s.Problem {
		return nil // the human knows
	}
	problem, err := service.Explain(ctx, o.URL)
	if err != nil {
		f.Log.Warn("cannot say everything about a broken output", "url", o.URL, "error", err)
		problem = s.Problem
	}
	if last {
		known.problem = s.Problem
		return f.present(ctx, u, o, s.Version, problem, false)
	}
	note := fmt.Sprintf("What you handed in at %s is not ready for a human yet. Repair it on the same branch and hand it in again.\n\n%s", o.URL, problem)
	return f.onOutput(ctx, u, o, func(u *unit.Unit) (string, error) {
		return "back to its agent: " + problem, u.Return(note, f.Now())
	})
}

// present lets a human decide on an output as it is now.
func (f *Flume) present(ctx context.Context, u unit.Unit, o unit.Output, version, problem string, unchecked bool) error {
	if o.Ready && o.Version == version && o.Problem == problem && o.Unchecked == unchecked {
		return nil
	}
	return f.onOutput(ctx, u, o, func(u *unit.Unit) (string, error) {
		detail := "ready for a decision: " + o.URL
		if problem != "" {
			detail = "needs a decision, and is not in order: " + problem
		}
		return detail, u.Present(o.URL, version, problem, unchecked, f.Now())
	})
}

// onOutput takes a step because of what was seen of an output. Asking a service
// takes time, so it does nothing when the unit has moved on meanwhile.
func (f *Flume) onOutput(ctx context.Context, seen unit.Unit, o unit.Output, step func(*unit.Unit) (detail string, err error)) error {
	moved := errors.New("the unit has moved on")
	err := f.change(ctx, seen.Key, func(u *unit.Unit) (string, error) {
		if u.Run != seen.Run || u.Status != seen.Status || !slices.Contains(u.Outputs, o) {
			return "", moved
		}
		return step(u)
	})
	if errors.Is(err, moved) {
		return nil
	}
	return err
}

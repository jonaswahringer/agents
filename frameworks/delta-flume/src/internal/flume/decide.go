package flume

import (
	"context"
	"errors"
	"fmt"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// The functions here are what a human decides about a unit that waits for them.

// Seen is what the human had before them when they decided.
type Seen struct {
	Key unit.Key
	Run int
	// URL and Version are of the output, when the decision is about one.
	URL, Version string
}

// ErrEmpty: the agent would start again without knowing why.
var ErrEmpty = errors.New("write what the agent should know")

// ErrChanged: the decision is about something that is no longer there.
var ErrChanged = errors.New("this has changed since you saw it; look again")

// Answer gives an agent the answer to its question.
func (f *Flume) Answer(ctx context.Context, seen Seen, text, by string) error {
	if text == "" {
		return ErrEmpty
	}
	return f.decide(ctx, seen, func(u *unit.Unit) (string, error) { return "answered by " + by, u.Answer(text, f.Now()) })
}

// Revise asks for changes to what a unit has handed in.
func (f *Flume) Revise(ctx context.Context, seen Seen, note, by string) error {
	if note == "" {
		return ErrEmpty
	}
	return f.decide(ctx, seen, func(u *unit.Unit) (string, error) {
		return by + " wants changes: " + note, u.Revise(note, f.Now())
	})
}

// TryAgain queues a unit that failed again. The note goes to its agent, and can
// be empty.
func (f *Flume) TryAgain(ctx context.Context, seen Seen, note, by string) error {
	return f.decide(ctx, seen, func(u *unit.Unit) (string, error) { return "retried by " + by, u.Retry(note, f.Now()) })
}

// Accept accepts one output in the version that the human saw.
func (f *Flume) Accept(ctx context.Context, seen Seen, by string) error {
	o, err := f.ready(ctx, seen)
	if err != nil {
		return err
	}
	if s := f.Services[o.Kind]; s != nil {
		if err := s.Accept(ctx, o); err != nil {
			return err
		}
	}
	if s, ok := f.Services[o.Kind].(Watched); ok {
		// The service may only have put it in line.
		if now, err := s.Status(ctx, o.URL); err != nil {
			return err
		} else if now.State != output.Accepted {
			return output.ErrLater
		}
	}
	return f.record(ctx, seen, unit.Accepted, func(u *unit.Unit) (string, error) {
		return "accepted by " + by + ": " + o.URL, u.Accept(o.URL, f.Now())
	})
}

// TurnDown turns one output down.
func (f *Flume) TurnDown(ctx context.Context, seen Seen, by string) error {
	o, err := f.ready(ctx, seen)
	if err != nil {
		return err
	}
	if s := f.Services[o.Kind]; s != nil {
		if err := s.TurnDown(ctx, o); err != nil {
			return err
		}
	}
	return f.record(ctx, seen, unit.TurnedDown, func(u *unit.Unit) (string, error) {
		return "turned down by " + by + ": " + o.URL, u.TurnDown(o.URL, f.Now())
	})
}

// Drop ends a unit that asks something or failed, and turns down what it has
// handed in.
func (f *Flume) Drop(ctx context.Context, seen Seen, by string) error {
	u, err := f.seen(ctx, seen)
	if err != nil {
		return err
	}
	if u.Status != unit.InputRequired && u.Status != unit.Failed {
		return ErrChanged
	}
	for _, o := range u.With(unit.Waiting) {
		if s := f.Services[o.Kind]; s != nil {
			if err := s.TurnDown(ctx, o); err != nil {
				return err
			}
		}
	}
	return f.decide(ctx, seen, func(u *unit.Unit) (string, error) { return "dropped by " + by, u.Drop(f.Now()) })
}

// ready is the output that a decision is about, when a human can decide on it.
func (f *Flume) ready(ctx context.Context, seen Seen) (o unit.Output, err error) {
	u, err := f.seen(ctx, seen)
	if err != nil {
		return o, err
	}
	for _, o := range u.With(unit.Waiting) {
		if u.Status == unit.InReview && o.URL == seen.URL && o.Version == seen.Version && o.Ready {
			return o, nil
		}
	}
	return o, ErrChanged
}

func (f *Flume) seen(ctx context.Context, seen Seen) (*unit.Unit, error) {
	u, err := f.Store.Unit(ctx, seen.Key)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknown, seen.Key)
	}
	if u.Run != seen.Run {
		return nil, ErrChanged
	}
	return u, nil
}

// decide takes a step for a human, unless the unit has moved on.
func (f *Flume) decide(ctx context.Context, seen Seen, step func(*unit.Unit) (detail string, err error)) error {
	err := f.change(ctx, seen.Key, func(u *unit.Unit) (string, error) {
		if u.Run != seen.Run {
			return "", ErrChanged
		}
		return step(u)
	})
	if errors.Is(err, unit.ErrStatus) {
		return ErrChanged
	}
	return err
}

// record writes down a decision that the service has carried out already. The
// regular look at the output can have been faster.
func (f *Flume) record(ctx context.Context, seen Seen, d unit.Decision, step func(*unit.Unit) (detail string, err error)) error {
	known := errors.New("known")
	// It has happened, even when the human no longer waits for the answer.
	err := f.change(context.WithoutCancel(ctx), seen.Key, func(u *unit.Unit) (string, error) {
		for _, o := range u.With(d) {
			if o.URL == seen.URL {
				return "", known
			}
		}
		return step(u)
	})
	if errors.Is(err, known) {
		return nil
	}
	return err
}

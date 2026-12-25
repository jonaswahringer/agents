// Package schedule is the trigger that comes with delta-flume: it sends the
// agent of an instance on its round when the instance file says so.
package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

const (
	// Subject is what the unit of an instance's round is called. All rounds
	// share it, so a new one updates what the last one left open.
	Subject = "round"
	// Trigger is the name of this trigger.
	Trigger = "schedule"
)

// Clock starts the rounds.
type Clock struct {
	Projects interface {
		// Instances returns every instance it can read, whatever the error.
		Instances(ctx context.Context) ([]project.Instance, error)
	}
	Store interface {
		Unit(ctx context.Context, key unit.Key) (*unit.Unit, error)
		// Looked is when the clock last looked at this schedule of an instance,
		// or zero. SaveLooked remembers it.
		Looked(ctx context.Context, key unit.Key, schedule string) (time.Time, error)
		SaveLooked(ctx context.Context, key unit.Key, schedule string, at time.Time) error
		// KeepLooked forgets the schedules of all other instances.
		KeepLooked(ctx context.Context, keys []unit.Key) error
	}
	Intake interface {
		Take(ctx context.Context, in unit.Submission) (api.Receipt, error)
	}
	Log *slog.Logger
	Now func() time.Time
}

// Keep starts what is due until ctx ends. A round that came due while the
// server was away starts late, and several of them only once.
func (c *Clock) Keep(ctx context.Context, every time.Duration) {
	said := ""
	for {
		err := c.look(ctx)
		if now := fmt.Sprint(err); err != nil && now != said && ctx.Err() == nil {
			c.Log.Warn("cannot follow every schedule", "error", err)
			said = now
		} else if err == nil {
			said = ""
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (c *Clock) look(ctx context.Context) error {
	all, err := c.Projects.Instances(ctx)
	failed := []error{err}
	var keys []unit.Key
	for _, i := range all {
		keys = append(keys, i.Key(Subject))
		if err := c.lookAt(ctx, i); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", i.Key(Subject), err))
		}
	}
	// Only when every file could be read is a missing one really gone.
	if err == nil {
		failed = append(failed, c.Store.KeepLooked(ctx, keys))
	}
	return errors.Join(failed...)
}

func (c *Clock) lookAt(ctx context.Context, i project.Instance) error {
	now, key := c.Now(), i.Key(Subject)
	due := i.Schedule.Last(now)
	looked, err := c.Store.Looked(ctx, key, i.Schedule.String())
	if err != nil {
		return err
	}
	if !looked.IsZero() && !looked.Before(due) {
		return nil
	}
	// A new schedule waits for its first time. None at all is remembered too,
	// so the old one is new when it comes back.
	if !looked.IsZero() && !i.Paused {
		if err := c.start(ctx, key, due); err != nil {
			return err
		}
	}
	return c.Store.SaveLooked(ctx, key, i.Schedule.String(), now)
}

// start hands in a round, unless the last one is not over. One that waits for a
// review is taken up again, and its agent updates what is open.
func (c *Clock) start(ctx context.Context, key unit.Key, due time.Time) error {
	last, err := c.Store.Unit(ctx, key)
	if err != nil {
		return err
	}
	if last != nil && slices.Contains([]unit.Status{unit.Queued, unit.Running, unit.InputRequired}, last.Status) {
		c.Log.Info("a round is left out, because the last one is not over", "key", key.String(), "status", last.Status)
		return nil
	}
	_, err = c.Intake.Take(ctx, unit.Submission{
		Key: key, Priority: unit.Low, TriggerName: Trigger, TriggeredBy: "delta-flume",
		Message: "This is the regular round of " + due.Format("Monday, 2 January 2006, 15:04") + ". Look through everything that your vessel covers. When nothing needs doing, hand in nothing.",
	})
	return err
}

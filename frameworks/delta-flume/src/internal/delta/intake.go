// Package delta routes work: it checks what comes in and makes units of it, for
// flume to do.
package delta

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Store keeps the units. See store.DB.
type Store interface {
	Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error
}

// Vessels says whether there is a vessel instance for a key. See flume.Flume.
type Vessels interface {
	Check(ctx context.Context, key unit.Key) error
}

// Intake is the one way in for work that has a key.
type Intake struct {
	Store   Store
	Vessels Vessels
	Log     *slog.Logger
	Now     func() time.Time
}

// ErrInvalid is in the error for a submission that is wrong in itself.
var ErrInvalid = errors.New("not valid")

// Take makes a unit of a submission, or gives its message to the unit that has
// its key. It fills in when that was.
func (i *Intake) Take(ctx context.Context, in unit.Submission) (receipt api.Receipt, err error) {
	now := i.Now()
	in.TriggeredAt = now
	if err := in.Check(); err != nil {
		return receipt, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := i.Vessels.Check(ctx, in.Key); err != nil {
		return receipt, err
	}
	err = i.Store.Change(ctx, in.Key, func(old *unit.Unit) (*unit.Unit, string, error) {
		if old == nil {
			first := unit.New(in, now)
			receipt = api.Receipt{Result: api.Queued, Status: first.Status}
			return &first, "first message, from " + in.TriggerName, nil
		}
		fresh, err := old.Receive(in, now)
		if err != nil {
			return nil, "", err
		}
		if !fresh {
			receipt = api.Receipt{Result: api.Dropped, Status: old.Status}
			return nil, "", nil
		}
		receipt = api.Receipt{Result: api.Updated, Status: old.Status}
		return old, "new message, from " + in.TriggerName, nil
	})
	if err == nil {
		i.Log.Info(string(receipt.Result), "key", in.Key.String(), "status", receipt.Status, "trigger", in.TriggerName, "by", in.TriggeredBy)
	}
	return receipt, err
}

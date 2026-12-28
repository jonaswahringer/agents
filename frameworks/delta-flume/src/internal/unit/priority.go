package unit

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// Priority says which unit leaves the queue first. The trigger sets it, and
// delta-flume never changes the one it stores.
type Priority int

const (
	// The zero value is no priority at all, so a forgotten one is noticed.
	Low Priority = iota + 1
	Normal
	High
	Critical
)

var priorityNames = map[Priority]string{Low: "low", Normal: "normal", High: "high", Critical: "critical"}

// ParsePriority reads low, normal, high or critical.
func ParsePriority(s string) (Priority, error) {
	for p, name := range priorityNames {
		if name == s {
			return p, nil
		}
	}
	return 0, fmt.Errorf("priority %q: want low, normal, high or critical", s)
}

func (p Priority) String() string {
	if name, ok := priorityNames[p]; ok {
		return name
	}
	return fmt.Sprintf("priority(%d)", int(p))
}

// MarshalText writes a priority as its name, so JSON shows "high" and not 3.
func (p Priority) MarshalText() ([]byte, error) {
	if _, ok := priorityNames[p]; !ok {
		return nil, fmt.Errorf("priority %d is out of range", int(p))
	}
	return []byte(priorityNames[p]), nil
}

func (p *Priority) UnmarshalText(text []byte) (err error) {
	*p, err = ParsePriority(string(text))
	return err
}

// RaiseEvery is how long a unit waits for each step up, unless configured.
const RaiseEvery = 14 * 24 * time.Hour

// raised is the priority a unit counts as after waiting this long: one step
// up per every, and never past High. When every is 0, nothing is raised.
func (p Priority) raised(waited, every time.Duration) Priority {
	if every <= 0 || waited < every || p >= High {
		return p
	}
	return Priority(min(int64(p)+int64(waited/every), int64(High)))
}

// SortQueue puts queued units in the order they start: highest priority
// first, then the one that has waited longest. Waiting raises what a unit
// counts as here, one step per raiseEvery.
func SortQueue(units []Unit, now time.Time, raiseEvery time.Duration) {
	counts := func(u Unit) Priority { return u.Priority.raised(now.Sub(u.QueuedAt), raiseEvery) }
	slices.SortStableFunc(units, func(a, b Unit) int {
		return cmp.Or(cmp.Compare(counts(b), counts(a)), a.QueuedAt.Compare(b.QueuedAt))
	})
}

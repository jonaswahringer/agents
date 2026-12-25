package node

import (
	"context"
	"fmt"
	"os"
	"time"
)

// The watcher's limits. A test makes them short.
var (
	// silence is how long an agent may print nothing. It prints something for
	// every step it takes. A runner must see to it that a single command of
	// the agent's cannot take this long.
	silence = 20 * time.Minute
	// lookEvery is how often the watcher looks.
	lookEvery = 10 * time.Second
	// minute is the unit of an allowance.
	minute = time.Minute
)

// watch gives up on an agent that is silent, or that takes much longer than
// its unit should. log is the file it prints to. It ends with ctx.
//
// The times are this node's own: they leave out when the machine was asleep,
// and start again with the node.
func watch(ctx context.Context, giveUp func(error), log string, allowance time.Duration) {
	limit := allowance + allowance/2
	began, heard, size := time.Now(), time.Now(), int64(-1)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookEvery):
		}
		if info, err := os.Stat(log); err == nil && info.Size() != size {
			heard, size = time.Now(), info.Size()
		}
		switch {
		case time.Since(heard) >= silence:
			giveUp(fmt.Errorf("the agent was stopped: it was silent for %s", spell(silence)))
			return
		case limit > 0 && time.Since(began) >= limit:
			giveUp(fmt.Errorf("the agent was stopped: it worked for %s, and %s are planned for a unit like this", spell(limit), spell(allowance)))
			return
		}
	}
}

// spell writes a duration as a person would, such as 3 h or 90 min.
func spell(d time.Duration) string {
	switch {
	case d >= time.Hour && d%time.Hour == 0:
		return fmt.Sprintf("%d h", d/time.Hour)
	case d >= time.Minute:
		return fmt.Sprintf("%d min", d/time.Minute)
	}
	return d.String()
}

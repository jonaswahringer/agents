package node

import (
	"context"
	"fmt"
	"os"
	"time"
)

// Silence is how long an agent may print nothing. It prints something for every
// step it takes. A runner must see to it that a single command of the agent's
// cannot take this long.
const Silence = 20 * time.Minute

// A test makes these short.
var (
	// lookEvery is how often the watcher looks.
	lookEvery = 10 * time.Second
	// minute is the unit of an allowance.
	minute = time.Minute
)

// gaveUp is why the watcher has stopped something.
type gaveUp struct{ why string }

func (g *gaveUp) Error() string { return "the agent was stopped: " + g.why }

// watch gives up on an agent that is silent, or that takes much longer than
// its unit should. log is the file it prints to, and worked how long others
// have worked on the same run before.
// It ends with ctx.
//
// The times are this node's own: they leave out when the machine was asleep,
// and start again with the node.
func watch(ctx context.Context, giveUp func(error), log string, silence, allowance, worked time.Duration) {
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
			giveUp(&gaveUp{"it was silent for " + spell(silence)})
			return
		case limit > 0 && worked+time.Since(began) >= limit:
			giveUp(&gaveUp{fmt.Sprintf("it worked for %s, and %s are planned for a unit like this", spell(limit), spell(allowance))})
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

package node

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/steps"
)

// agent is one run on this machine, from the preparation of its folder on.
type agent struct {
	api.Work
	log  *slog.Logger
	stop context.CancelFunc
	// over is closed when nothing of the run is left, and reason says why it
	// ended then.
	over   chan struct{}
	reason string
	// worked is how long its programs have run, since the node started.
	worked time.Duration

	mu sync.Mutex
	// progress is how far the run is, as saved in file.
	progress steps.Progress
	file     string
	// turn is nil while nobody works on the run who may hand something in.
	turn *turn
}

// turn is one time that the agent writes. Only then can it say something, and
// only with the pass of that time.
type turn struct {
	pass string
	// said is closed once the agent has said that it is finished, or has asked.
	said chan struct{}
}

func (t *turn) isOver() bool {
	select {
	case <-t.said:
		return true
	default:
		return false
	}
}

var errSaid = errors.New("you have already said how this run ended")

// begin loads how far the unit is, and starts this run or goes on with it.
func (a *agent) begin(file, told string) error {
	p, err := steps.Load(file)
	if err != nil {
		return fmt.Errorf("read how far the unit is: %w", err)
	}
	a.mu.Lock()
	a.progress, a.file = p, file
	a.mu.Unlock()
	return a.advance(func(p *steps.Progress) { p.Start(a.Run.Run, told) })
}

func (a *agent) now() steps.Progress {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.progress
}

// advance changes how far the run is, and saves it. What could not be saved has
// not happened.
func (a *agent) advance(change func(*steps.Progress)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.save(change)
}

func (a *agent) save(change func(*steps.Progress)) error {
	old, next := a.progress, a.progress
	change(&next)
	if err := next.Save(a.file); err != nil {
		return fmt.Errorf("save how far the unit is: %w", err)
	}
	a.progress = next
	if old.Next != "" && old.Next != next.Next {
		a.log.Info("step is saved", "round", old.Round, "step", string(old.Next), "next", string(next.Next))
	}
	return nil
}

// listen gives the agent its turn, and silence ends it.
func (a *agent) listen() *turn {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.turn = &turn{rand.Text(), make(chan struct{})}
	return a.turn
}

func (a *agent) silence() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.turn = nil
}

// has says whether this is the pass of the agent whose turn it is.
func (a *agent) has(pass string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.turn != nil && subtle.ConstantTimeCompare([]byte(a.turn.pass), []byte(pass)) == 1
}

// says takes in something that the agent says, and nothing more after the last.
// It is saved before the agent hears that it was taken.
func (a *agent) says(change func(*steps.Progress), last bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turn == nil || a.turn.isOver() {
		return errSaid
	}
	if err := a.save(change); err != nil {
		return err
	}
	if last {
		close(a.turn.said)
	}
	return nil
}

// may says whether the agent's vessel produces this kind of output.
func (a *agent) may(kind string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turn == nil || a.turn.isOver() {
		return errSaid
	}
	if !slices.Contains(a.Outputs, kind) {
		return fmt.Errorf("this vessel does not hand in a %s, only: %s", kind, strings.Join(a.Outputs, ", "))
	}
	return nil
}

func (a *agent) isOver() bool {
	select {
	case <-a.over:
		return true
	default:
		return false
	}
}

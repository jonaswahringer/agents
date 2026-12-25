// Package node runs agents on this machine. It asks the server what it should
// be running, and starts and stops agents until that is so.
package node

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
)

// Server is what the node needs of the server. See client.Client.
type Server interface {
	Sync(ctx context.Context, report api.Report) ([]api.Work, error)
	Done(ctx context.Context, run api.Run) error
	Ask(ctx context.Context, asked api.Asked) error
}

// Config is how a node works.
type Config struct {
	Server Server
	Runner Runner
	// Folder is the node's own.
	Folder string
	// Capacity is how many agents run at the same time, and Has what vessel
	// instances can need of this machine.
	Capacity int
	Has      []string
	Log      *slog.Logger
	// Every is how often the node reports to the server.
	Every time.Duration
}

// Node runs agents.
type Node struct {
	Config
	address string // where flume answers the agents
	bin     string // the folder that has the program under the name flume
	author  []string
	clones  clones
	// wake makes the node report early.
	wake chan struct{}

	mu     sync.Mutex
	agents []*agent
}

// agent is one run on this machine, from the preparation of its folder on.
type agent struct {
	api.Work
	pass string
	stop context.CancelFunc
	// over is closed when nothing of the run is left, and reason says why it
	// ended then.
	over   chan struct{}
	reason string
	// said is set once the server knows from the agent how its run ended.
	said atomic.Bool
}

func (a *agent) isOver() bool {
	select {
	case <-a.over:
		return true
	default:
		return false
	}
}

// Run runs a node until ctx ends, and then stops its agents. The server still
// has their units as running, so the next start goes on with them.
func Run(ctx context.Context, c Config) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	n := &Node{Config: c, address: listener.Addr().String(), clones: newClones(c.Folder), wake: make(chan struct{}, 1)}
	stopAnswering := n.answer(listener)
	defer stopAnswering()
	if n.bin, err = install(c.Folder); err != nil {
		return err
	}
	n.author = author(ctx)
	if err := sweep(n.runs(), time.Now().Add(-keep)); err != nil {
		n.Log.Warn("cannot remove old folders", "error", err)
	}
	n.Log.Info("ready", "capacity", c.Capacity, "has", c.Has)
	connected := true
	for {
		err := n.sync(ctx)
		if (err == nil) != connected && ctx.Err() == nil {
			connected = err == nil
			if connected {
				n.Log.Info("the server answers again")
			} else {
				n.Log.Warn("the server does not answer; its agents go on", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			n.stopAll()
			return nil
		case <-n.wake:
		case <-time.After(c.Every):
		}
	}
}

// sync tells the server what ended, and makes the agents here match its
// answer.
func (n *Node) sync(ctx context.Context) error {
	report := api.Report{Capacity: n.Capacity, Has: n.Has, Ended: []api.Ended{}}
	reported := map[*agent]bool{}
	for _, a := range n.all() {
		if a.isOver() {
			report.Ended = append(report.Ended, api.Ended{Run: a.Run, Reason: a.reason})
			reported[a] = true
		}
	}
	work, err := n.Server.Sync(ctx, report)
	if err != nil {
		return err
	}
	listed := map[api.Run]bool{}
	for _, w := range work {
		listed[w.Run] = true
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	var kept []*agent
	busy := map[string]bool{} // the folders in use
	for _, a := range n.agents {
		if reported[a] {
			continue
		}
		if !listed[a.Run] {
			a.stop()
		}
		kept = append(kept, a)
		busy[a.Branch] = true
		delete(listed, a.Run)
	}
	n.agents = kept
	for _, w := range work {
		// A new run waits until the one before it has left the folder.
		if listed[w.Run] && !busy[w.Branch] && w.Task != "" {
			n.agents = append(n.agents, n.start(ctx, w))
		}
	}
	return nil
}

// start runs an agent in the background.
func (n *Node) start(ctx context.Context, w api.Work) *agent {
	ctx, stop := context.WithCancel(ctx)
	a := &agent{Work: w, pass: rand.Text(), stop: stop, over: make(chan struct{})}
	log := n.Log.With("key", w.Key.String(), "run", w.Run.Run)
	log.Info("starting")
	go func() {
		defer stop()
		a.reason = n.run(ctx, a)
		log.Info("ended", "reason", a.reason)
		close(a.over)
		n.wakeUp()
	}()
	return a
}

func (n *Node) wakeUp() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *Node) all() []*agent {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]*agent(nil), n.agents...)
}

func (n *Node) stopAll() {
	all := n.all()
	for _, a := range all {
		a.stop()
	}
	for _, a := range all {
		<-a.over
	}
}

// errStopped: the server or the user ended the run, and not the agent.
var errStopped = errors.New("stopped")

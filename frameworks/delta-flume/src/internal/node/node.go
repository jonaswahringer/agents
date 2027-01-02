// Package node runs agents on this machine. It asks the server what it should
// be running, and starts and stops agents until that is so.
package node

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
)

// Server is what the node needs of the server. See client.Client.
type Server interface {
	Sync(ctx context.Context, report api.Report) (api.Plan, error)
	Done(ctx context.Context, run api.Run) error
	Ask(ctx context.Context, asked api.Asked) error
	HandIn(ctx context.Context, o api.HandedIn) error
	Vessels(ctx context.Context) ([]api.Vessel, error)
}

// PullRequests is where changes are proposed. See github.GitHub.
type PullRequests interface {
	Propose(ctx context.Context, p output.Proposal) (url string, err error)
}

// Reports is where reports are kept. See reports.Command.
type Reports interface {
	Publish(ctx context.Context, path string) (url string, err error)
}

// Config is how a node works.
type Config struct {
	Server Server
	Runner Runner
	// PullRequests and Reports are nil when this machine has none.
	PullRequests PullRequests
	Reports      Reports
	// Folder is the node's own.
	Folder string
	// Private are folders that no agent may read, besides those that hold
	// something of a person's on every machine.
	Private []string
	// Capacity is how many agents run at the same time, and Has what vessel
	// instances can need of this machine.
	Capacity int
	Has      []string
	// MinFree is how many bytes of the disk should stay free.
	MinFree int64
	Log     *slog.Logger
	// Every is how often the node reports to the server.
	Every time.Duration
	// Silence is after how long an agent that prints nothing is stopped.
	Silence time.Duration
}

// Node runs agents.
type Node struct {
	Config
	// address is where flume answers the agents, and packages the same place
	// for package managers.
	address, packages string
	bin               string // the folder that has the program under the name flume
	author            []string
	clones            clones
	// wake makes the node report early.
	wake chan struct{}

	mu     sync.Mutex
	agents []*agent
	// busy are the folders of the units that the server has given to this node,
	// and finished those that nobody needs any more, both by its last answer.
	busy, finished map[place]bool
	// cleaning is the folder that a sweep is in. No agent starts there.
	cleaning place

	// sweeps is true while a sweep goes on in the background.
	sweeps   atomic.Bool
	sweeping sync.WaitGroup
	swept    time.Time
	// mayAsk is true while the server can say which units are finished.
	mayAsk bool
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

	mu sync.Mutex
	// unsent is what the agent has said and the server has not heard yet, in
	// order.
	unsent []statement
	// said is set once the agent has said how its run ended.
	said bool
}

// statement tells the server something that an agent has said.
type statement func(context.Context) error

var errSaid = errors.New("you have already said how this run ended")

// says takes in something that the agent says, and nothing more after the
// last. When the server is away, the agent need not wait for it: tell brings it
// there later.
func (a *agent) says(ctx context.Context, s statement, last bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.said {
		return errSaid
	}
	err := a.send(ctx)
	if err == nil {
		err = s(ctx)
	}
	if isRefusal(err) {
		return err // so the agent can put it right
	}
	if err != nil {
		a.unsent = append(a.unsent, s)
	}
	a.said = last
	return nil
}

func (a *agent) hasSaid() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.said
}

// tell brings the server what the agent has said, unless it knows. It fails
// only when the server is away.
func (a *agent) tell(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.send(ctx)
}

func (a *agent) send(ctx context.Context) error {
	for len(a.unsent) > 0 {
		// A refusal is the end of it too: the agent is no longer there to
		// put it right, and the server has a reason.
		if err := a.unsent[0](ctx); err != nil && !isRefusal(err) {
			return err
		}
		a.unsent = a.unsent[1:]
	}
	return nil
}

// isRefusal: the server has answered, and would answer the same again.
func isRefusal(err error) bool {
	refused := (*client.Refused)(nil)
	return errors.As(err, &refused)
}

func (a *agent) isOver() bool {
	select {
	case <-a.over:
		return true
	default:
		return false
	}
}

// loopback is another way to write 127.0.0.1. Package managers never use a
// proxy for that one, and the sandbox lets nothing out except through its own.
const loopback = "127.1"

// Run runs a node until ctx ends, and then stops its agents. The server still
// has their units as running, so the next start goes on with them.
func Run(ctx context.Context, c Config) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	n := &Node{Config: c, address: "127.0.0.1:" + port, packages: loopback + ":" + port, clones: newClones(c.Folder), wake: make(chan struct{}, 1)}
	stopAnswering := n.answer(listener)
	defer stopAnswering()
	if n.bin, err = install(c.Folder); err != nil {
		return err
	}
	n.author = author(ctx)
	defer n.sweeping.Wait()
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
	held := n.held()
	if n.mayAsk {
		report.Holds = held
	}
	reported := map[*agent]bool{}
	var stuck error
	for _, a := range n.all() {
		over := a.isOver() // before it is told, because an agent speaks before it is over
		if err := a.tell(ctx); err != nil {
			// The server may only be unable to take in this one thing, so the
			// other agents and their units must not wait for it.
			stuck = errors.Join(stuck, err)
			continue
		}
		if over {
			report.Ended = append(report.Ended, api.Ended{Run: a.Run, Reason: short(a.reason)})
			reported[a] = true
		}
	}
	plan, err := n.Server.Sync(ctx, report)
	n.mayAsk = err == nil && plan.Finished != nil
	if err != nil {
		return err
	}
	listed := map[api.Run]bool{}
	for _, w := range plan.Work {
		listed[w.Run] = true
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	n.busy, n.finished = map[place]bool{}, map[place]bool{}
	for _, branch := range plan.Finished {
		if slices.Contains(report.Holds, branch) { // other names can lead to the same folder
			n.finished[n.place(branch)] = true
		}
	}
	var kept []*agent
	for _, a := range n.agents {
		if reported[a] {
			continue
		}
		if !listed[a.Run] {
			a.stop()
		}
		kept = append(kept, a)
		n.busy[n.place(a.Branch)] = true
		delete(listed, a.Run)
	}
	n.agents = kept
	for _, w := range plan.Work {
		// A new run waits until the one before it, or a sweep, has left the folder.
		p := n.place(w.Branch)
		if listed[w.Run] && !n.busy[p] && n.cleaning != p && w.Task != "" {
			n.agents = append(n.agents, n.start(ctx, w))
		}
		n.busy[p] = true
	}
	n.sweep(ctx, held)
	return stuck
}

// short cuts a reason to what a person wants to read. An agent can have
// printed anything, and the server does not take reports of any size.
func short(reason string) string {
	const most = 500
	reason = strings.ToValidUTF8(reason, "")
	if len(reason) > most {
		reason = strings.ToValidUTF8(reason[:most], "") + "…"
	}
	return reason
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

package node

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/relay"
)

// answer serves the agents' flume commands on loopback. Every request must
// carry the pass of a run that is going on, and can only be about that run.
// It also passes package downloads on, which need no pass.
func (n *Node) answer(listener net.Listener) (stop func()) {
	mux := http.NewServeMux()
	packages := relay.New()
	for _, path := range packages.Paths() {
		mux.Handle("GET "+path, packages)
	}
	mux.Handle("POST "+api.AgentDone, n.from(func(r *http.Request, a *agent) (any, error) {
		return n.end(r, a, func(ctx context.Context) error { return n.Server.Done(ctx, a.Run) })
	}))
	mux.Handle("POST "+api.AgentAsk, n.from(func(r *http.Request, a *agent) (any, error) {
		var in api.Question
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		return n.end(r, a, func(ctx context.Context) error {
			return n.Server.Ask(ctx, api.Asked{Run: a.Run, Question: in.Question})
		})
	}))
	mux.Handle("POST "+api.AgentPR, n.from(n.pullRequest))
	mux.Handle("POST "+api.AgentReport, n.from(n.report))
	server := &http.Server{Handler: mux, ReadTimeout: 10 * time.Second}
	go server.Serve(listener)
	return func() { server.Close() }
}

// from finds the agent that is calling.
func (n *Node) from(do func(*http.Request, *agent) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		code, body := http.StatusUnauthorized, any(api.Error{Error: "this run is over"})
		if a := n.agentWith(access.Bearer(r.Header.Get("Authorization"))); a != nil {
			answer, err := do(r, a)
			code, body = http.StatusOK, answer
			if err != nil {
				code, body = http.StatusConflict, api.Error{Error: err.Error()}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(body)
	})
}

func (n *Node) agentWith(pass string) *agent {
	for _, a := range n.all() {
		if !a.isOver() && subtle.ConstantTimeCompare([]byte(a.pass), []byte(pass)) == 1 {
			return a
		}
	}
	return nil
}

// end takes in how an agent ends its run. The agent must not wait for the
// server longer than its own request can take.
func (n *Node) end(r *http.Request, a *agent, last func(context.Context) error) (any, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	defer n.wakeUp()
	return struct{}{}, a.says(ctx, last)
}

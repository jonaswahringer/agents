package node

import (
	"encoding/json"
	"net"
	"net/http"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/relay"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
	"github.com/jonaswahringer/delta-flume/src/internal/steps"
)

// answer serves the agents' flume commands on loopback. Every request must
// carry the pass of an agent whose turn it is, and can only be about its run.
// It also passes package downloads on, which need no pass.
func (n *Node) answer(listener net.Listener) (stop func()) {
	mux := http.NewServeMux()
	packages := relay.New()
	for _, path := range packages.Paths() {
		mux.Handle("GET "+path, packages)
	}
	mux.Handle("POST "+api.AgentDone, n.from(func(r *http.Request, a *agent) (any, error) {
		return struct{}{}, a.says((*steps.Progress).Wrote, true)
	}))
	mux.Handle("POST "+api.AgentAsk, n.from(func(r *http.Request, a *agent) (any, error) {
		var in api.Question
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		return struct{}{}, a.says(func(p *steps.Progress) { p.Asks(in.Question) }, true)
	}))
	mux.Handle("POST "+api.AgentPR, n.from(n.pullRequest))
	mux.Handle("POST "+api.AgentReport, n.from(n.report))
	mux.Handle("GET "+api.AgentVessels, n.from(n.vessels))
	mux.Handle("POST "+api.AgentPropose, n.from(n.propose))
	server := &http.Server{Handler: mux, ReadTimeout: 30 * time.Second}
	go server.Serve(listener)
	return func() { server.Close() }
}

// maxBody leaves room for the largest pack, which grows by a third on its way,
// and for what goes with it.
const maxBody = repo.MaxPack/3*4 + 16<<20

// from finds the agent that is calling.
func (n *Node) from(do func(*http.Request, *agent) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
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
		if a.has(pass) {
			return a
		}
	}
	return nil
}

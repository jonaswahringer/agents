package node

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

// answer serves the agents' flume commands on loopback. Every request must
// carry the pass of a run that is going on, and can only be about that run.
func (n *Node) answer(listener net.Listener) (stop func()) {
	mux := http.NewServeMux()
	mux.Handle("POST "+api.AgentDone, n.from(func(r *http.Request, a *agent) error {
		return n.tell(r.Context(), func(ctx context.Context) error { return n.Server.Done(ctx, a.Run) })
	}))
	mux.Handle("POST "+api.AgentAsk, n.from(func(r *http.Request, a *agent) error {
		var in api.Question
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return err
		}
		return n.tell(r.Context(), func(ctx context.Context) error {
			return n.Server.Ask(ctx, api.Asked{Run: a.Run, Question: in.Question})
		})
	}))
	server := &http.Server{Handler: mux, ReadTimeout: 10 * time.Second}
	go server.Serve(listener)
	return func() { server.Close() }
}

// from finds the agent that is calling.
func (n *Node) from(do func(*http.Request, *agent) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		code, body := http.StatusOK, any(struct{}{})
		if a := n.agentWith(access.Bearer(r.Header.Get("Authorization"))); a == nil {
			code, body = http.StatusUnauthorized, api.Error{Error: "this run is over"}
		} else if err := do(r, a); err != nil {
			code, body = http.StatusConflict, api.Error{Error: err.Error()}
		} else {
			a.said.Store(true)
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

// tell brings something an agent said to the server. The server may be away
// for a moment, such as for an update, and an agent says it only once.
func (n *Node) tell(ctx context.Context, say func(context.Context) error) error {
	for wait := time.Second; ; wait *= 2 {
		err := say(ctx)
		if refused := (*client.Refused)(nil); err == nil || errors.As(err, &refused) || wait > 16*time.Second {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

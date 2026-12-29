// Package join lets a new computer in. The computer asks, and shows a code. The
// user sees the same code in the inbox, and allows the computer there.
//
// The computer makes the secret of its token itself, and asks with it. So once
// it is allowed, its token works, and no secret has to be handed over.
package join

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

// Store keeps the tokens. See store.DB.
type Store interface {
	AddToken(ctx context.Context, t access.Token) error
	Tokens(ctx context.Context) ([]access.Token, error)
	Token(ctx context.Context, hash string) (access.Token, error)
}

// Request is a computer that asks to be let in.
type Request struct {
	// ID is in the address of the page where the user decides.
	ID string
	// Name is the one that its token will have.
	Name string
	// Code is what the computer and the page both show, so the user knows that
	// the page is about the computer in front of them.
	Code string

	hash    string // of its secret
	ends    time.Time
	refused bool
}

// State is what became of a request.
type State string

const (
	Waiting State = "waiting"
	Allowed State = "allowed"
	Refused State = "refused"
	// Ended: nobody decided in time, or the server has started again since.
	Ended State = "ended"
)

var (
	// ErrEnded: there is no such request, or no longer.
	ErrEnded = errors.New("this request has ended")
	// ErrFull: anyone on the network can ask, so there is a limit.
	ErrFull = errors.New("too many computers are asking to connect; try again in ten minutes")
)

const (
	lasts = 10 * time.Minute
	most  = 20
)

// Requests are the open ones. A restart forgets them.
type Requests struct {
	Store Store
	Log   *slog.Logger
	Now   func() time.Time

	mu   sync.Mutex
	open map[string]*Request // by their ID
}

// Ask opens a request for a computer whose secret has this hash. When another
// one has its name already, it gets a number.
func (r *Requests) Ask(ctx context.Context, name, hash string) (Request, error) {
	if err := access.CheckName(name); err != nil {
		return Request{}, err
	}
	tokens, err := r.Store.Tokens(ctx)
	if err != nil {
		return Request{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forget()
	if len(r.open) >= most {
		return Request{}, ErrFull
	}
	taken := map[string]bool{}
	for _, t := range tokens {
		taken[t.Name] = true
	}
	for _, one := range r.open {
		taken[one.Name] = taken[one.Name] || !one.refused
	}
	code := rand.Text()
	one := &Request{
		ID: rand.Text(), Name: access.FreeName(name, taken), Code: code[:4] + "-" + code[4:8],
		hash: hash, ends: r.Now().Add(lasts),
	}
	if r.open == nil {
		r.open = map[string]*Request{}
	}
	r.open[one.ID] = one
	r.Log.Info("a computer asks to connect", "name", one.Name)
	return *one, nil
}

// Find returns a request that waits for a decision, or ErrEnded.
func (r *Requests) Find(id string) (Request, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one, err := r.waiting(id)
	if err != nil {
		return Request{}, err
	}
	return *one, nil
}

// Allow lets a computer in. by is the browser it was decided in.
func (r *Requests) Allow(ctx context.Context, id, by string) (Request, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one, err := r.waiting(id)
	if err != nil {
		return Request{}, err
	}
	token := access.Token{Name: one.Name, Kind: access.Device, CreatedAt: r.Now(), Hash: one.hash}
	if err := r.Store.AddToken(ctx, token); err != nil {
		return Request{}, err
	}
	delete(r.open, id)
	r.Log.Info("computer connected", "name", one.Name, "by", by)
	return *one, nil
}

// Refuse turns a computer away.
func (r *Requests) Refuse(id, by string) (Request, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	one, err := r.waiting(id)
	if err != nil {
		return Request{}, err
	}
	one.refused = true // it is kept, so the computer hears of it
	r.Log.Info("computer refused", "name", one.Name, "by", by)
	return *one, nil
}

// State tells a computer what became of its request.
func (r *Requests) State(ctx context.Context, hash string) (State, error) {
	if state := r.undecided(hash); state != "" {
		return state, nil
	}
	_, err := r.Store.Token(ctx, hash)
	if errors.Is(err, access.ErrUnknown) {
		return Ended, nil
	}
	return Allowed, err
}

// undecided is the state of a request that did not lead to a token, or "".
func (r *Requests) undecided(hash string) State {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forget()
	for _, one := range r.open {
		switch {
		case one.hash != hash:
		case one.refused:
			return Refused
		default:
			return Waiting
		}
	}
	return ""
}

// waiting and forget need the lock.
func (r *Requests) waiting(id string) (*Request, error) {
	r.forget()
	if one := r.open[id]; one != nil && !one.refused {
		return one, nil
	}
	return nil, ErrEnded
}

func (r *Requests) forget() {
	for id, one := range r.open {
		if r.Now().After(one.ends) {
			delete(r.open, id)
		}
	}
}

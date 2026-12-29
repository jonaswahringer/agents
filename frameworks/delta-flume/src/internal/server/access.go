package server

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

// answering is a request handler that knows who is calling. What it returns
// is sent as JSON, and an error is turned into the right refusal.
type answering func(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error)

// only lets a request through when it shows a token of one of the kinds. It is
// the only way in: every path of the API is behind it, but for stranger's.
func (s *Server) only(kinds []access.Kind, next answering) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, err := s.caller(r)
		if errors.Is(err, access.ErrUnknown) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.refuse(w, r, errWho)
			return
		}
		if err == nil && !slices.Contains(kinds, caller.Kind) {
			s.Log.Warn("refused", "caller", caller.Name, "kind", caller.Kind, "path", r.URL.Path)
			err = errKind
		}
		if err != nil {
			s.refuse(w, r, err)
			return
		}
		answer, err := next(w, r, caller)
		s.reply(w, r, answer, err)
	})
}

// stranger lets a computer through that has made a secret and is not known by
// it yet. It gets the hash of that secret.
func (s *Server) stranger(next func(w http.ResponseWriter, r *http.Request, hash string) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret := access.Bearer(r.Header.Get("Authorization"))
		if !access.IsWhole(access.Device, secret) {
			s.refuse(w, r, errWho)
			return
		}
		answer, err := next(w, r, access.Hash(secret))
		s.reply(w, r, answer, err)
	})
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request, answer any, err error) {
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	s.answer(w, http.StatusOK, answer)
}

var (
	errWho  = errors.New("the server does not know this token, or no longer; connect this computer with: delta-flume connect --server <address>")
	errKind = errors.New("this token is not allowed to do that")
)

func (s *Server) caller(r *http.Request) (access.Token, error) {
	secret := access.Bearer(r.Header.Get("Authorization"))
	if secret == "" {
		return access.Token{}, access.ErrUnknown
	}
	return s.Store.Token(r.Context(), access.Hash(secret))
}

// Tokens is the part of the store that keeps the tokens. See store.DB.
type Tokens interface {
	AddToken(ctx context.Context, t access.Token) error
	RemoveToken(ctx context.Context, name string) error
	Tokens(ctx context.Context) ([]access.Token, error)
	Token(ctx context.Context, hash string) (access.Token, error)
}

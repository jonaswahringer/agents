// Package server is flume's API. Every unit comes in through it, so every
// check on a unit is made here.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Store keeps the units. See store.DB.
type Store interface {
	Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error
}

// Projects says whether the vessel instance that owns a key exists.
type Projects interface {
	Find(ctx context.Context, key unit.Key) error
}

// Server answers the API.
type Server struct {
	Store    Store
	Projects Projects
	// Sender is who hands units in. Only the user who runs the server can
	// reach it, so there is one.
	Sender string
	Log    *slog.Logger
	Now    func() time.Time
}

// Handler is the API as an HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+api.Units, s.submit)
	return mux
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	in, err := readSubmission(w, r)
	if err != nil {
		s.refuse(w, http.StatusBadRequest, err)
		return
	}
	now := s.Now()
	receipt, err := s.takeIn(r.Context(), unit.Submission{
		Key: in.Key, Message: in.Message, Priority: in.Priority,
		TriggerName: in.TriggerName, TriggeredBy: s.Sender, TriggeredAt: now,
	}, now)
	switch {
	case errors.Is(err, errInvalid):
		s.refuse(w, http.StatusBadRequest, err)
	case errors.Is(err, project.ErrUnknown):
		s.refuse(w, http.StatusNotFound, err)
	case err != nil:
		s.Log.Error("submit failed", "key", in.Key.String(), "error", err)
		s.refuse(w, http.StatusInternalServerError, err)
	default:
		s.Log.Info(string(receipt.Result), "key", in.Key.String(), "status", receipt.Status, "trigger", in.TriggerName)
		s.answer(w, http.StatusOK, receipt)
	}
}

var errInvalid = errors.New("the unit is not valid")

// takeIn puts a submission in the queue, or gives it to the unit that has its
// key.
func (s *Server) takeIn(ctx context.Context, in unit.Submission, now time.Time) (receipt api.Receipt, err error) {
	if err := in.Check(); err != nil {
		return receipt, fmt.Errorf("%w: %w", errInvalid, err)
	}
	if err := s.Projects.Find(ctx, in.Key); err != nil {
		return receipt, err
	}
	err = s.Store.Change(ctx, in.Key, func(old *unit.Unit) (*unit.Unit, string, error) {
		if old == nil {
			first := unit.New(in, now)
			receipt = api.Receipt{Result: api.Queued, Status: first.Status}
			return &first, "first message, from " + in.TriggerName, nil
		}
		fresh, err := old.Receive(in, now)
		if err != nil {
			return nil, "", err
		}
		if !fresh {
			receipt = api.Receipt{Result: api.Dropped, Status: old.Status}
			return nil, "", nil
		}
		receipt = api.Receipt{Result: api.Updated, Status: old.Status}
		return old, "new message, from " + in.TriggerName, nil
	})
	return receipt, err
}

// maxBody is the most a submission can hold, in bytes.
const maxBody = 1 << 20

// readSubmission reads the one JSON object in a request. It refuses fields it
// does not know, so a misspelled one is not lost.
func readSubmission(w http.ResponseWriter, r *http.Request) (in api.Submission, err error) {
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	body.DisallowUnknownFields()
	if err := body.Decode(&in); err != nil {
		return in, fmt.Errorf("read the unit: %w", err)
	}
	if _, err := body.Token(); err != io.EOF {
		return in, errors.New("read the unit: there is something after the JSON object")
	}
	return in, nil
}

func (s *Server) refuse(w http.ResponseWriter, code int, err error) {
	s.answer(w, code, api.Error{Error: err.Error()})
}

func (s *Server) answer(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.Log.Warn("the caller did not get its answer", "error", err)
	}
}

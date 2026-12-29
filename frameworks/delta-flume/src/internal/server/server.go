// Package server is delta-flume's API: it says who may do what, and hands each
// request to delta or flume.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/delta"
	"github.com/jonaswahringer/delta-flume/src/internal/flume"
	"github.com/jonaswahringer/delta-flume/src/internal/inbox"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// Projects says which projects there are. See project.Projects.
type Projects interface {
	Add(ctx context.Context, p project.Project) error
	List(ctx context.Context) ([]project.Project, error)
}

// Server answers the API.
type Server struct {
	Store    Tokens
	Projects Projects
	Intake   *delta.Intake
	Flume    *flume.Flume
	Push     *push.Pusher
	Inbox    *inbox.Inbox
	Joins    *join.Requests
	// Version is that of the program.
	Version string
	// App answers the app that shows messages. See bark.App.
	App http.Handler
	Log *slog.Logger
	Now func() time.Time
}

// Handler is the API as an HTTP handler, and the inbox. It says who may use each
// path of the API; the inbox and the app for messages have doors of their own,
// and a computer that is not connected yet can ask to be.
func (s *Server) Handler() http.Handler {
	var (
		device  = []access.Kind{access.Device}
		node    = []access.Kind{access.Node}
		handsIn = []access.Kind{access.Device, access.Script}
		anyone  = []access.Kind{access.Device, access.Script, access.Node}
	)
	mux := http.NewServeMux()
	for path, handler := range map[string]http.Handler{
		"GET " + api.Me:                         s.only(anyone, s.me),
		"GET " + api.Version:                    s.only(anyone, s.version),
		"POST " + api.Triggers:                  s.only(handsIn, s.trigger),
		"GET " + api.Units:                      s.only(device, s.units),
		"POST " + api.Retry:                     s.only(device, s.retry),
		"POST " + api.Sync:                      s.only(node, s.sync),
		"POST " + api.Done:                      s.only(node, s.done),
		"POST " + api.Ask:                       s.only(node, s.ask),
		"POST " + api.Output:                    s.only(node, s.output),
		"GET " + api.Vessels:                    s.only(node, s.vessels),
		"GET " + api.Projects:                   s.only(device, s.projects),
		"POST " + api.Projects:                  s.only(device, s.addProject),
		"GET " + api.Tokens:                     s.only(device, s.tokens),
		"POST " + api.Tokens:                    s.only(device, s.addToken),
		"DELETE " + api.Tokens + "/{name}":      s.only(device, s.removeToken),
		"GET " + api.PushDevices:                s.only(device, s.pushDevices),
		"DELETE " + api.PushDevices + "/{name}": s.only(device, s.removePushDevice),
		"POST " + api.PushTest:                  s.only(device, s.testPush),
		"POST " + api.Invites:                   s.only(device, s.invite),
		"POST " + api.Join:                      s.stranger(s.askToJoin),
		"GET " + api.Join:                       s.stranger(s.joined),
		inbox.Path:                              s.Inbox.Handler(),
		push.AppPath:                            s.App,
		"GET /{$}":                              http.RedirectHandler(inbox.Path, http.StatusSeeOther),
	} {
		mux.Handle(path, handler)
	}
	return mux
}

func (s *Server) me(_ http.ResponseWriter, _ *http.Request, caller access.Token) (any, error) {
	return caller, nil
}

func (s *Server) version(http.ResponseWriter, *http.Request, access.Token) (any, error) {
	return api.Versioned{Version: s.Version}, nil
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.NewInvite
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = caller.Name
	}
	if err := access.CheckName(in.Name); err != nil {
		return nil, err
	}
	link := s.Inbox.Invite(in.Name)
	if link == "" {
		link = s.Inbox.InvitePath(in.Name)
	}
	return api.Invite{Link: link}, nil
}

func (s *Server) askToJoin(w http.ResponseWriter, r *http.Request, hash string) (any, error) {
	var in api.AskToJoin
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	one, err := s.Joins.Ask(in.Name, hash)
	if err != nil {
		return nil, err
	}
	return api.Joining{Link: s.Inbox.Address + inbox.JoinPath(one.ID), Code: one.Code}, nil
}

func (s *Server) joined(_ http.ResponseWriter, r *http.Request, hash string) (any, error) {
	state, name, err := s.Joins.State(r.Context(), hash)
	return api.Joined{State: state, Name: name}, err
}

func (s *Server) trigger(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.Trigger
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	return s.Intake.Take(r.Context(), unit.Submission{
		Key: in.Key, Message: in.Message, Priority: in.Priority, TriggerName: in.TriggerName, TriggeredBy: caller.Name,
	})
}

func (s *Server) units(_ http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	if r.URL.Query().Has("all") {
		return s.Flume.Units(r.Context())
	}
	return s.Flume.Units(r.Context(), unit.Unfinished...)
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.Retried
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	return struct{}{}, s.Flume.Retry(r.Context(), in.Key, in.Note, caller.Name)
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.Report
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	// What the node reports has happened, whether or not it hears the answer.
	return s.Flume.Sync(context.WithoutCancel(r.Context()), caller.Name, in)
}

func (s *Server) done(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.Run
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	return struct{}{}, s.Flume.Done(r.Context(), caller.Name, in)
}

func (s *Server) ask(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.Asked
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Question) == "" {
		return nil, invalid(errors.New("the question is empty"))
	}
	return struct{}{}, s.Flume.Ask(r.Context(), caller.Name, in)
}

func (s *Server) output(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.HandedIn
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if in.Kind == output.Route {
		return struct{}{}, s.Flume.HandIn(r.Context(), caller.Name, in)
	}
	if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return nil, invalid(fmt.Errorf("%q is not the address of an output", in.URL))
	}
	return struct{}{}, s.Flume.HandIn(r.Context(), caller.Name, in)
}

func (s *Server) vessels(_ http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	return s.Flume.Vessels(r.Context())
}

func (s *Server) projects(_ http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	return s.Projects.List(r.Context())
}

func (s *Server) addProject(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in project.Project
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	if err := s.Projects.Add(r.Context(), in); err != nil {
		return nil, err
	}
	s.Log.Info("project added", "name", in.Name, "by", caller.Name)
	return in, nil
}

func (s *Server) tokens(_ http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	return s.Store.Tokens(r.Context())
}

func (s *Server) addToken(w http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	var in api.NewToken
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	kind, err := access.ParseKind(string(in.Kind))
	if err != nil {
		return nil, invalid(err)
	}
	token, secret, err := access.New(in.Name, kind, s.Now())
	if err != nil {
		return nil, invalid(err)
	}
	if err := s.Store.AddToken(r.Context(), token); err != nil {
		return nil, err
	}
	s.Log.Info("token created", "name", token.Name, "kind", token.Kind, "by", caller.Name)
	return api.Secret{Secret: secret}, nil
}

func (s *Server) removeToken(_ http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	name := r.PathValue("name")
	if err := s.Store.RemoveToken(r.Context(), name); err != nil {
		return nil, err
	}
	s.Log.Info("token removed", "name", name, "by", caller.Name)
	return struct{}{}, nil
}

// maxBody is the most a request can hold, in bytes.
const maxBody = 1 << 20

// read reads the one JSON object in a request. It refuses fields it does not
// know, so a misspelled one is not lost.
func read(w http.ResponseWriter, r *http.Request, into any) error {
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	body.DisallowUnknownFields()
	if err := body.Decode(into); err != nil {
		return invalid(fmt.Errorf("read the request: %w", err))
	}
	if _, err := body.Token(); err != io.EOF {
		return invalid(errors.New("read the request: there is something after the JSON object"))
	}
	return nil
}

// errInvalid is in the error for a request that is wrong in itself.
var errInvalid = errors.New("not valid")

func invalid(err error) error { return fmt.Errorf("%w: %w", errInvalid, err) }

// codes are the answers to errors that are the caller's to solve. Any other
// error is the server's own.
var codes = []struct {
	err  error
	code int
}{
	{errWho, http.StatusUnauthorized},
	{errKind, http.StatusForbidden},
	{errInvalid, http.StatusBadRequest},
	{delta.ErrInvalid, http.StatusBadRequest},
	{project.ErrInvalid, http.StatusBadRequest},
	{project.ErrInstance, http.StatusBadRequest},
	{vessel.ErrNoType, http.StatusBadRequest},
	{project.ErrUnknown, http.StatusNotFound},
	{flume.ErrUnknown, http.StatusNotFound},
	{access.ErrUnknown, http.StatusNotFound},
	{project.ErrTaken, http.StatusConflict},
	{access.ErrTaken, http.StatusConflict},
	{flume.ErrKind, http.StatusBadRequest},
	{flume.ErrForeign, http.StatusBadRequest},
	{flume.ErrRoute, http.StatusBadRequest},
	{access.ErrName, http.StatusBadRequest},
	{push.ErrUnknown, http.StatusNotFound},
	{push.ErrNone, http.StatusConflict},
	{push.ErrNotYet, http.StatusConflict},
	{unit.ErrOldRun, http.StatusConflict},
	{unit.ErrStatus, http.StatusConflict},
	{join.ErrFull, http.StatusTooManyRequests},
	{access.ErrLast, http.StatusConflict},
}

func (s *Server) refuse(w http.ResponseWriter, r *http.Request, err error) {
	code := http.StatusInternalServerError
	for _, known := range codes {
		if errors.Is(err, known.err) {
			code = known.code
			break
		}
	}
	if code == http.StatusInternalServerError {
		s.Log.Error("failed", "request", r.Method+" "+r.URL.Path, "error", err)
	}
	s.answer(w, code, api.Error{Error: err.Error()})
}

func (s *Server) answer(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.Log.Warn("the caller did not get its answer", "error", err)
	}
}

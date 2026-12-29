// Package inbox is the web page where the user sees everything that waits for
// them, and decides on it. It works without scripts, and only in a browser
// that an invite or a connected browser has let in.
package inbox

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/flume"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Flume carries out what the user decides. See flume.Flume.
type Flume interface {
	Units(ctx context.Context, statuses ...unit.Status) ([]api.Unit, error)
	Answer(ctx context.Context, seen flume.Seen, text, by string) error
	Revise(ctx context.Context, seen flume.Seen, note, by string) error
	Accept(ctx context.Context, seen flume.Seen, by string) error
	TurnDown(ctx context.Context, seen flume.Seen, by string) error
	Drop(ctx context.Context, seen flume.Seen, by string) error
	TryAgain(ctx context.Context, seen flume.Seen, note, by string) error
}

// Triage takes new ideas. See delta.Triage.
type Triage interface {
	// Desks are the places that take one.
	Desks(ctx context.Context) ([]string, error)
	Idea(ctx context.Context, desk, text, by string) (unit.Key, api.Receipt, error)
}

// Store keeps the reports, and the browsers that were let in. See store.DB.
type Store interface {
	UnreadReports(ctx context.Context) ([]unit.Report, error)
	ReadReports(ctx context.Context, limit int) ([]unit.Report, error)
	OpenReport(ctx context.Context, id string, now time.Time) (*unit.Report, error)
	AddToken(ctx context.Context, t access.Token) error
	Token(ctx context.Context, hash string) (access.Token, error)
	Tokens(ctx context.Context) ([]access.Token, error)
}

// Messages brings messages to the device that a browser is on. See push.Pusher.
type Messages interface {
	// Setup fails with push.ErrUnknown for a device that was not added.
	Setup(ctx context.Context, device string) (push.Setup, error)
	Add(ctx context.Context, device string) error
	Test(ctx context.Context, device string) error
	Remove(ctx context.Context, device string) error
}

// Joins lets new computers in. See join.Requests.
type Joins interface {
	Find(id string) (join.Request, error)
	Allow(ctx context.Context, id, by string) (access.Token, error)
	Refuse(id, by string) (join.Request, error)
}

// Inbox serves the page.
type Inbox struct {
	Flume  Flume
	Triage Triage
	Store  Store
	// Messages sets up the messages on a device.
	Messages Messages
	// Joins are the computers that ask to be let in.
	Joins Joins
	// Address is where the user's devices reach the server, such as
	// http://100.64.0.1:7420. It is empty when they cannot.
	Address string
	Log     *slog.Logger
	Now     func() time.Time

	invites invites
	asks    asks
}

// Path is where the inbox is on the server. The browser sends its cookie only
// there.
const Path = "/inbox/"

// Unit is the address of a unit's card, or "" when devices cannot reach it.
func (i *Inbox) Unit(key unit.Key) string {
	return i.link(url.URL{Path: Path, Fragment: key.String()})
}

// Report is the address that opens a report and marks it as read.
func (i *Inbox) Report(id string) string {
	return i.link(url.URL{Path: Path + "reports/" + id})
}

// Home is the address of the inbox, or "" like the others.
func (i *Inbox) Home() string { return i.link(url.URL{Path: Path}) }

func (i *Inbox) link(to url.URL) string {
	if i.Address == "" {
		return ""
	}
	return i.Address + to.String()
}

// Handler answers everything below Path.
func (i *Inbox) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+Path+"{$}", i.known(i.home))
	mux.HandleFunc("GET "+Path+"now", i.known(i.now))
	mux.HandleFunc("GET "+Path+"reports/{id}", i.known(i.report))
	mux.HandleFunc("GET "+Path+"connect/{secret}", i.askIn)
	mux.HandleFunc("POST "+Path+"connect/{secret}", i.letIn)
	mux.HandleFunc("POST "+Path+"ask", i.ask)
	mux.HandleFunc("POST "+Path+"approve", i.known(i.approve))
	mux.HandleFunc("GET "+JoinPath("{id}"), i.known(i.computer))
	mux.HandleFunc("POST "+JoinPath("{id}")+"/allow", i.known(i.allow))
	mux.HandleFunc("POST "+JoinPath("{id}")+"/refuse", i.known(i.refuse))
	for path, do := range map[string]decision{
		"answer":    i.Flume.Answer,
		"revise":    i.Flume.Revise,
		"retry":     i.Flume.TryAgain,
		"accept":    func(ctx context.Context, seen flume.Seen, _, by string) error { return i.Flume.Accept(ctx, seen, by) },
		"turn-down": func(ctx context.Context, seen flume.Seen, _, by string) error { return i.Flume.TurnDown(ctx, seen, by) },
		"drop":      func(ctx context.Context, seen flume.Seen, _, by string) error { return i.Flume.Drop(ctx, seen, by) },
	} {
		mux.HandleFunc("POST "+Path+path, i.known(i.decide(do)))
	}
	mux.HandleFunc("POST "+Path+"idea", i.known(i.idea))
	mux.HandleFunc("GET "+messagesPath, i.known(i.messages))
	mux.HandleFunc("POST "+messagesPath, i.known(i.addMessages))
	mux.HandleFunc("POST "+messagesPath+"/test", i.known(i.testMessages))
	mux.HandleFunc("POST "+messagesPath+"/stop", i.known(i.stopMessages))
	for _, name := range []string{"style.css", "shared.js", "page.js", "messages.js"} {
		mux.HandleFunc("GET "+Path+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, name) })
	}
	return guarded(mux)
}

//go:embed page.html messages.html style.css shared.js page.js messages.js
var files embed.FS

// guarded keeps other pages from using this one: they can neither send forms
// here nor show it inside themselves. Nothing that an agent wrote can run here.
func guarded(next http.Handler) http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range map[string]string{
			"Content-Security-Policy": "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
			"Referrer-Policy":         "same-origin", // the browser says where a form comes from only with this
			"X-Content-Type-Options":  "nosniff",
			"Cache-Control":           "no-store",
		} {
			w.Header().Set(name, value)
		}
		next.ServeHTTP(w, r)
	}))
}

// decision is one thing the user can do about a unit.
type decision func(ctx context.Context, seen flume.Seen, text, by string) error

// maxForm is the most a form can hold, in bytes.
const maxForm = 1 << 20

func (i *Inbox) decide(do decision) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, by string) {
		text := typed(w, r)
		seen := flume.Seen{URL: r.PostFormValue("url"), Version: r.PostFormValue("version")}
		var badRun error
		seen.Run, badRun = strconv.Atoi(r.PostFormValue("run"))
		if err := errors.Join(seen.Key.UnmarshalText([]byte(r.PostFormValue("key"))), badRun); err != nil {
			i.show(w, r, http.StatusBadRequest, notice{Text: "That form was not complete.", Typed: text})
			return
		}
		err := do(r.Context(), seen, text, by)
		switch {
		case err == nil:
			http.Redirect(w, r, Path, http.StatusSeeOther)
		case errors.Is(err, output.ErrLater), errors.Is(err, flume.ErrEmpty), errors.Is(err, flume.ErrChanged), errors.Is(err, flume.ErrUnknown), errors.Is(err, unit.ErrStatus):
			i.show(w, r, http.StatusConflict, notice{Text: err.Error(), About: seen.Key, Typed: text})
		default:
			i.Log.Warn("a decision failed", "key", seen.Key.String(), "by", by, "error", err)
			i.show(w, r, http.StatusBadGateway, notice{Text: err.Error(), About: seen.Key, Typed: text})
		}
	}
}

// typed is what the user wrote into a form.
func typed(w http.ResponseWriter, r *http.Request) string {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	return strings.TrimSpace(strings.ReplaceAll(r.PostFormValue("text"), "\r\n", "\n"))
}

func (i *Inbox) idea(w http.ResponseWriter, r *http.Request, by string) {
	text := typed(w, r)
	key, receipt, err := i.Triage.Idea(r.Context(), r.PostFormValue("desk"), text, by)
	switch {
	case err != nil:
		i.Log.Warn("cannot take an idea", "by", by, "error", err)
		i.show(w, r, http.StatusBadGateway, notice{Text: err.Error(), Typed: text})
	case receipt.Result == api.Dropped:
		i.show(w, r, http.StatusConflict, notice{Text: "You have had this idea before, and it is " + words(receipt.Status) + ".", About: key, Typed: text})
	default:
		http.Redirect(w, r, Path, http.StatusSeeOther)
	}
}

// report opens a report where it is.
func (i *Inbox) report(w http.ResponseWriter, r *http.Request, _ string) {
	report, err := i.Store.OpenReport(r.Context(), r.PathValue("id"), i.Now())
	switch {
	case err != nil:
		i.fail(w, err)
	case report == nil:
		i.show(w, r, http.StatusNotFound, notice{Text: "There is no such report."})
	default:
		http.Redirect(w, r, report.URL, http.StatusSeeOther)
	}
}

// readShown is how many of the reports that were read stay on the page.
const readShown = 20

func (i *Inbox) home(w http.ResponseWriter, r *http.Request, _ string) {
	var n notice
	if r.URL.Query().Has("connected") {
		n = notice{Good: true, Text: "The other browser is connected. It opens your inbox in a few seconds."}
	}
	i.show(w, r, http.StatusOK, n)
}

func (i *Inbox) show(w http.ResponseWriter, r *http.Request, code int, n notice) {
	page, err := i.page(r.Context())
	if err != nil {
		i.fail(w, err)
		return
	}
	page.Notice = n
	if page.Desks, err = i.Triage.Desks(r.Context()); err != nil && r.Context().Err() == nil {
		i.Log.Warn("cannot tell where new ideas go", "error", err) // the rest of the page still helps
	}
	i.render(w, code, "inbox", page)
}

// now answers with the page's State, so an open page can tell that it is old.
func (i *Inbox) now(w http.ResponseWriter, r *http.Request, _ string) {
	page, err := i.page(r.Context())
	if err != nil {
		i.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, page.State)
}

func (i *Inbox) page(ctx context.Context) (p page, err error) {
	units, err := i.Flume.Units(ctx, unit.Unfinished...)
	if err != nil {
		return p, err
	}
	unread, err := i.Store.UnreadReports(ctx)
	if err != nil {
		return p, err
	}
	read, err := i.Store.ReadReports(ctx, readShown)
	if err != nil {
		return p, err
	}
	p, err = newPage(units, unread, read, i.Now())
	if p.Asked = i.asks.any(i.Now()); p.Asked {
		p.State += "-asked"
	}
	return p, err
}

func (i *Inbox) fail(w http.ResponseWriter, err error) {
	i.Log.Error("cannot show the inbox", "error", err)
	i.render(w, http.StatusInternalServerError, "message", message{"Something is wrong", "The server cannot show the inbox. Its log says why."})
}

// render fills in a template first, so half a page is never sent.
func (i *Inbox) render(w http.ResponseWriter, code int, name string, data any) {
	var page bytes.Buffer
	if err := templates.ExecuteTemplate(&page, name, data); err != nil {
		i.Log.Error("cannot make a page", "page", name, "error", err)
		http.Error(w, "The server cannot make this page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	w.Write(page.Bytes())
}

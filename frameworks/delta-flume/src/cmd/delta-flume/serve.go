package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/bark"
	"github.com/jonaswahringer/delta-flume/src/internal/delta"
	"github.com/jonaswahringer/delta-flume/src/internal/flume"
	"github.com/jonaswahringer/delta-flume/src/internal/github"
	"github.com/jonaswahringer/delta-flume/src/internal/inbox"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/schedule"
	"github.com/jonaswahringer/delta-flume/src/internal/server"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/vessels"
)

const serveUsage = `delta-flume serve runs the server until you stop it.

  --listen  an address in your private network (default 127.0.0.1:7420, which
            only this machine can reach)
  --url     where your devices reach it, when that is another address, such as
            https://mini.example.ts.net:7420. Messages link there,
            and the app for them connects there.
  --raise-every  how long work waits in the queue for each step up in
            priority, such as 168h (default 336h, two weeks; 0 is never)

Its files are in ~/.delta-flume/server, or in $DELTA_FLUME_HOME/server. A
start connects this machine to it, if it has no connection.json yet. If you
lost all tokens, move that file away and start again.
`

func serve(ctx context.Context, c call) (err error) {
	flags := c.flags(serveUsage)
	address := flags.String("listen", "127.0.0.1:7420", "")
	reach := flags.String("url", "", "")
	raise := flags.Duration("raise-every", unit.RaiseEvery, "")
	if done, err := c.parse(flags); done {
		return err
	}
	if u, err := url.Parse(*reach); err != nil || *reach != "" && (u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || strings.Trim(u.Path, "/") != "") {
		return fmt.Errorf("--url %q: want an address such as https://mini.example.ts.net:7420", *reach)
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	held, err := lock.Take(home.lock())
	if errors.Is(err, lock.ErrHeld) {
		return errors.New("another delta-flume server is already running")
	}
	if err != nil {
		return err
	}
	defer held.Close()
	db, err := store.Open(ctx, home.database())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	listener, err := server.Listen(*address)
	if err != nil {
		return err
	}
	defer listener.Close()
	log := slog.New(slog.NewTextHandler(c.stderr, nil))
	at := "http://" + listener.Addr().String()
	if err := connectSelf(ctx, db, home, at, log); err != nil {
		return err
	}
	log.Info("serving", "address", at)
	projects := project.New(home.clones(), db)
	routes := new(delta.Routes)
	services := map[string]flume.Service{output.Route: routes}
	if gh, err := github.Find(); err == nil {
		services[output.PullRequest] = gh
	} else {
		log.Warn("nobody can look after pull requests", "reason", err)
		services[output.PullRequest] = flume.Missing{Why: err}
	}
	flow := flume.New(flume.Config{
		Store: db, Projects: projects, Types: vessels.Files, Log: log, Now: time.Now, RaiseEvery: *raise,
		Services: services,
	})
	go flow.KeepChecking(ctx, time.Minute)
	if *reach == "" && !loopback(listener) {
		*reach = at
	}
	intake := &delta.Intake{Store: db, Vessels: flow, Log: log, Now: time.Now}
	routes.Intake = intake
	outside := strings.TrimSuffix(*reach, "/")
	joins := &join.Requests{Store: db, Log: log, Now: time.Now}
	box := &inbox.Inbox{Flume: flow, Joins: joins, Triage: &delta.Triage{Intake: intake, Vessels: flow}, Store: db, Address: outside, Log: log, Now: time.Now}
	pusher := &push.Pusher{Store: db, Service: bark.New(apple), Address: outside, Inbox: box, Log: log, Now: time.Now}
	box.Messages = pusher
	go pusher.Keep(ctx, 5*time.Second)
	clock := &schedule.Clock{Projects: projects, Store: db, Intake: intake, Log: log, Now: time.Now}
	go func() {
		// While the server was off, someone can have paused an instance or
		// changed its schedule. KeepFresh tells about what cannot be fetched.
		projects.Refresh(ctx)
		clock.Keep(ctx, 30*time.Second)
	}()
	api := &server.Server{Store: db, Projects: projects, Intake: intake, Flume: flow, Push: pusher, Inbox: box, Joins: joins, App: bark.App(pusher, log), Log: log, Now: time.Now}
	go projects.KeepFresh(ctx, 2*time.Minute, func(err error) {
		if ctx.Err() == nil {
			log.Warn("cannot fetch", "error", err)
		}
	})
	return server.Serve(ctx, listener, api.Handler())
}

// apple is where messages go. A test puts a server of its own there.
var apple = bark.Apple

// loopback reports whether only this machine can reach a listener.
func loopback(l net.Listener) bool {
	at, ok := l.Addr().(*net.TCPAddr)
	return ok && at.IP.IsLoopback()
}

// connectSelf connects the server's own machine, unless it uses another
// server. The first token has to come from somewhere, and whoever starts the
// server can read its files anyway.
func connectSelf(ctx context.Context, tokens server.Tokens, home home, address string, log *slog.Logger) error {
	have, err := readConnection(home.connectionFile())
	if errors.Is(err, errNotConnected) {
		return newConnection(ctx, tokens, home, address, log)
	}
	if err != nil {
		return err
	}
	_, err = tokens.Token(ctx, access.Hash(have.Token))
	if err == nil { // it is this server's own token, so only the address can be old
		return writeConnection(home.connectionFile(), connection{address, have.Token})
	}
	if !errors.Is(err, access.ErrUnknown) {
		return err
	}
	all, err := tokens.Tokens(ctx)
	if err != nil || len(all) > 0 {
		return err
	}
	if have.Server == address && access.IsSecretOf(access.Device, have.Token) {
		// The last start ended between the two steps of newConnection.
		return tokens.AddToken(ctx, access.Token{
			Name: machineName(), Kind: access.Device, CreatedAt: time.Now(), Hash: access.Hash(have.Token),
		})
	}
	return fmt.Errorf("this machine is connected to %s; move %s away to start a server of its own", have.Server, home.connectionFile())
}

// newConnection gives this machine a token. It is also the way back in when
// every token is lost.
func newConnection(ctx context.Context, tokens server.Tokens, home home, address string, log *slog.Logger) error {
	all, err := tokens.Tokens(ctx)
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, t := range all {
		taken[t.Name] = true
	}
	token, secret, err := access.New(access.FreeName(machineName(), taken), access.Device, time.Now())
	if err != nil {
		return err
	}
	// The file comes first: a token that nobody has would lock everyone out.
	if err := writeConnection(home.connectionFile(), connection{address, secret}); err != nil {
		return err
	}
	if err := tokens.AddToken(ctx, token); err != nil {
		return errors.Join(err, os.Remove(home.connectionFile()))
	}
	log.Info("connected this machine", "as", token.Name)
	return nil
}

// machineName is this machine's name in the form a token's name has.
func machineName() string {
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(strings.ToLower(name), ".")
	name = strings.Trim(regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(name, "-"), "-")
	if name == "" || len(name) > 55 { // leaves room for a number
		return "computer"
	}
	return name
}

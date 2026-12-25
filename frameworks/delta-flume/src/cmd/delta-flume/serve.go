package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/server"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
)

const serveUsage = `delta-flume serve runs the server until you stop it.

  --listen  an address in your private network (default 127.0.0.1:7420, which
            only this machine can reach)

Its files are in ~/.delta-flume/server, or in $DELTA_FLUME_HOME/server. The
first start connects this machine to it.
`

func serve(ctx context.Context, c call) (err error) {
	flags := c.flags(serveUsage)
	address := flags.String("listen", "127.0.0.1:7420", "")
	if done, err := c.parse(flags); done {
		return err
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	release, err := server.Lock(home.lock())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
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
	api := &server.Server{Store: db, Projects: project.New(home.clones(), db), Log: log, Now: time.Now}
	return server.Serve(ctx, listener, api.Handler())
}

// connectSelf connects the server's own machine. The first token has to come
// from somewhere, and whoever starts the server can read its files anyway.
func connectSelf(ctx context.Context, tokens server.Tokens, home home, address string, log *slog.Logger) error {
	have, err := home.readConnection()
	if err != nil && !errors.Is(err, errNotConnected) {
		return err
	}
	if err == nil {
		_, err := tokens.Token(ctx, access.Hash(have.Token))
		if err == nil { // it is this server's own token, so only the address can be old
			return home.writeConnection(connection{address, have.Token})
		}
		if !errors.Is(err, access.ErrUnknown) {
			return err
		}
	}
	all, tokensErr := tokens.Tokens(ctx)
	if tokensErr != nil || len(all) > 0 {
		return tokensErr // this machine uses another server, or none
	}
	if err == nil {
		return fmt.Errorf("this machine is connected to %s; move %s away to start a server of its own", have.Server, home.connectionFile())
	}
	token, secret, err := access.New(machineName(), access.Device, time.Now())
	if err != nil {
		return err
	}
	// The file comes first: a token that nobody has would lock everyone out.
	if err := home.writeConnection(connection{address, secret}); err != nil {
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
	if name == "" || len(name) > 63 {
		return "server"
	}
	return name
}

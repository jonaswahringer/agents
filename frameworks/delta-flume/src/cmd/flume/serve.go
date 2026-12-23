package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os/user"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/server"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
)

func serve(ctx context.Context, args []string, stderr io.Writer) (err error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprint(stderr, "flume serve runs the server until you stop it. Its files are in ~/.flume, or in $FLUME_HOME.\n")
	}
	if done, err := parse(flags, args, stderr); done {
		return err
	}

	home, err := findHome()
	if err != nil {
		return err
	}
	config, err := home.readConfig()
	if err != nil {
		return err
	}
	projects := project.New(config.Projects)
	if err := projects.Check(ctx); err != nil {
		return err
	}
	sender, err := user.Current()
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

	listener, err := server.Listen(home.socket())
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	log.Info("serving", "socket", home.socket(), "projects", len(config.Projects))
	api := &server.Server{Store: db, Projects: projects, Sender: sender.Username, Log: log, Now: time.Now}
	return server.Serve(ctx, listener, api.Handler())
}

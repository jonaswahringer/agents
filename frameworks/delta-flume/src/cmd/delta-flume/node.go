package main

import (
	"context"
	"errors"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/claude"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/github"
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
	"github.com/jonaswahringer/delta-flume/src/internal/reports"
)

const nodeUsage = `delta-flume node runs agents on this machine until you stop it. Its agents stop
with it, and go on where they were after the next start.

  --capacity  how many agents run at the same time (default 2)
  --has       what this machine has besides its system, such as docker; vessel
              instances ask for it under needs. Separate several with commas.
  --min-free  how many GB of the disk should stay free (default 15). With less,
              units that wait lose their downloads and the folders that the
              project's .gitignore names, such as node_modules. The one that was
              used longest ago goes first.
  --report-command
              the command that publishes a report. It gets the path of an HTML
              file as its last argument, and prints the report's address.
  --model     the model the agents use (default: the one Claude Code uses)

Pull requests are opened with GitHub's gh, which must be logged in here.
Connect it first, with a token of the kind node: delta-flume connect --with-token
`

func runNode(ctx context.Context, c call) error {
	flags := c.flags(nodeUsage)
	capacity := flags.Int("capacity", 2, "")
	has := flags.String("has", "", "")
	minFree := flags.Int64("min-free", 15, "")
	store := flags.String("report-command", "", "")
	model := flags.String("model", "", "")
	if done, err := c.parse(flags); done {
		return err
	}
	if *capacity < 0 {
		return errors.New("--capacity cannot be less than 0")
	}
	if *minFree < 0 {
		return errors.New("--min-free cannot be less than 0")
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	to, err := readConnection(home.nodeConnection())
	if errors.Is(err, errNotConnected) {
		return errors.New("this machine is not a node yet; give delta-flume connect --with-token a token of the kind node")
	}
	if err != nil {
		return err
	}
	server, err := client.New(to.Server, to.Token)
	if err != nil {
		return err
	}
	runner, err := claude.Find(ctx)
	if err != nil {
		return err
	}
	runner.Model = *model
	held, err := lock.Take(home.nodeLock())
	if errors.Is(err, lock.ErrHeld) {
		return errors.New("this machine runs a node already")
	}
	if err != nil {
		return err
	}
	defer held.Close()
	config := node.Config{
		Server: server, Runner: runner, Folder: home.nodeFolder(), Private: []string{string(home)}, Capacity: *capacity, Has: machineHas(*has),
		MinFree: *minFree * 1e9, Log: slog.New(slog.NewTextHandler(c.stderr, nil)), Every: 5 * time.Second, Silence: node.Silence,
	}
	if gh, err := github.Find(); err == nil {
		config.PullRequests = gh
	} else {
		config.Log.Warn("agents here cannot open pull requests", "reason", err)
	}
	if command := strings.Fields(*store); len(command) > 0 {
		config.Reports = reports.Command(command)
	}
	return node.Run(ctx, config)
}

// machineHas is what vessel instances can need of this machine.
func machineHas(more string) []string {
	system := runtime.GOOS
	if system == "darwin" {
		system = "macos"
	}
	has := []string{system}
	for _, one := range strings.Split(more, ",") {
		if one = strings.TrimSpace(one); one != "" {
			has = append(has, one)
		}
	}
	return has
}

// checkWeb is what an agent's program runs before it opens a web page.
func checkWeb(ctx context.Context, c call) error { return claude.CheckWeb(ctx, c.stdin) }

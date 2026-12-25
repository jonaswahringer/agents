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
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
)

const nodeUsage = `delta-flume node runs agents on this machine until you stop it. Its agents stop
with it, and go on where they were after the next start.

  --capacity  how many agents run at the same time (default 2)
  --has       what this machine has besides its system, such as docker; vessel
              instances ask for it under needs. Separate several with commas.
  --model     the model the agents use (default: the one Claude Code uses)

Connect it first, with a token of the kind node: delta-flume connect
`

func runNode(ctx context.Context, c call) error {
	flags := c.flags(nodeUsage)
	capacity := flags.Int("capacity", 2, "")
	has := flags.String("has", "", "")
	model := flags.String("model", "", "")
	if done, err := c.parse(flags); done {
		return err
	}
	if *capacity < 0 {
		return errors.New("--capacity cannot be less than 0")
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	to, err := readConnection(home.nodeConnection())
	if errors.Is(err, errNotConnected) {
		return errors.New("this machine is not a node yet; give delta-flume connect a token of the kind node")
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
	return node.Run(ctx, node.Config{
		Server: server, Runner: runner, Folder: home.nodeFolder(), Private: []string{string(home)}, Capacity: *capacity, Has: machineHas(*has),
		Log: slog.New(slog.NewTextHandler(c.stderr, nil)), Every: 5 * time.Second,
	})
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

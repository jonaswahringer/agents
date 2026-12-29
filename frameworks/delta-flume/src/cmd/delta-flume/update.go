package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	deltaflume "github.com/jonaswahringer/delta-flume"
)

const updateUsage = `delta-flume update replaces this program with the newest version. It does the same
as the command that installed it. Your connection stays as it is, and a server
or a node goes on with the old version until you restart it.
`

func update(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags(updateUsage)); done {
		return err
	}
	if err := isInstalled(); err != nil {
		return err
	}
	installer := exec.CommandContext(ctx, "/bin/sh")
	installer.Stdin = strings.NewReader(deltaflume.Installer)
	installer.Stdout, installer.Stderr = c.stdout, c.stderr
	err := installer.Run()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && ctx.Err() == nil {
		return errSaid
	}
	return err
}

// isInstalled fails when this program is not the one that the installer would
// replace. An update would then leave it as it is, and put another one there.
func isInstalled() error {
	is, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	place := filepath.Join(home, ".local", "bin", "delta-flume")
	this, err := os.Stat(is)
	if err != nil {
		return err
	}
	if there, err := os.Stat(place); err != nil || !os.SameFile(this, there) {
		return fmt.Errorf("this program is %s, and an update replaces only %s; update it in the way you installed it", is, place)
	}
	return nil
}

// Package box is what delta-flume would need from a sandbox: make one, run
// programs in it, put it to sleep, and remove it. Each tool is one small file.
package box

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Spec is what a sandbox is made of. It has no network and shares no folder.
type Spec struct {
	Image    string
	CPUs     int
	MemoryMB int
}

// Tool makes sandboxes.
type Tool interface {
	Name() string
	Create(ctx context.Context, name string, spec Spec) error
	// Command runs in the sandbox, with its in and out as a real program's.
	Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd
	Stop(ctx context.Context, name string) error
	Start(ctx context.Context, name string) error
	Remove(ctx context.Context, name string) error
	// List are the sandboxes that exist, for cleaning up after a crash.
	List(ctx context.Context) ([]string, error)
	// Awake are those that run. Asking a sandbox itself could wake it up.
	Awake(ctx context.Context) ([]string, error)
}

// Create makes a sandbox with a new name. If that fails, nothing of it stays:
// some tools keep a sandbox that they could not start.
func Create(ctx context.Context, t Tool, name string, spec Spec) error {
	names, err := t.List(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(names, name) { // it may have someone's work in it
		return fmt.Errorf("there is a sandbox %s already", name)
	}
	if err := t.Create(ctx, name, spec); err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		t.Remove(ctx, name) // often there is none, and that is an error too
		return err
	}
	return nil
}

// Tools are all that can be tried.
var Tools = map[string]Tool{}

func do(ctx context.Context, args ...string) error {
	_, err := read(ctx, args...)
	return err
}

func read(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	// What a tool leaves running does not belong to the folder of one run.
	cmd.Dir = "/"
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(args[:min(4, len(args))], " "), err, strings.TrimSpace(problem.String()))
	}
	return out.String(), nil
}

// Run runs a program and returns what it printed and its exit code.
func Run(ctx context.Context, t Tool, name string, env []string, in io.Reader, args ...string) (out string, code int, err error) {
	cmd := t.Command(ctx, name, env, args...)
	var all limited
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &all, &all
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		return all.text.String(), exit.ExitCode(), nil
	}
	return all.text.String(), 0, err
}

// limited keeps what a program prints, and ends one that prints too much:
// nothing from a sandbox can be trusted to end by itself.
type limited struct{ text bytes.Buffer }

const maxOutput = 32 << 20

func (l *limited) Write(p []byte) (int, error) {
	if l.text.Len()+len(p) > maxOutput {
		return 0, errors.New("the program prints too much")
	}
	return l.text.Write(p)
}

func environ(flag string, env []string) (args []string) {
	for _, pair := range env {
		args = append(args, flag, pair)
	}
	return args
}

func lookup(name, fallback string) string {
	if path := os.Getenv(name); path != "" {
		return path
	}
	return fallback
}

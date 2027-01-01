package box

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// micro is microsandbox: one small Linux machine for each sandbox.
type micro struct{ program string }

func init() { Tools["microsandbox"] = micro{lookup("MSB", "msb")} }

func (micro) Name() string { return "microsandbox" }

const (
	// room is how much a sandbox can fill. It takes from the machine only what
	// is in it.
	room = "20G"
	// idle ends a sandbox that a crash has left awake. Nothing is idle while a
	// program of the node is connected, as the session's link is for a whole
	// run. So this never ends a run: the limits of the node do.
	idle = "10m"
)

func (m micro) Create(ctx context.Context, name string, spec Spec) error {
	return do(ctx, m.program, "create", "--quiet", "--name", name, "--no-net", "--pull", "never",
		"--root-disk", room, "--idle-timeout", idle, "--cpus", fmt.Sprint(spec.CPUs), "--memory", fmt.Sprintf("%dM", spec.MemoryMB), spec.Image)
}

func (m micro) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	return m.exec(ctx, name, env, nil, args)
}

func (m micro) Root(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	return m.exec(ctx, name, env, []string{"--user", "root"}, args)
}

func (m micro) exec(ctx context.Context, name string, env, more, args []string) *exec.Cmd {
	full := slices.Concat([]string{"exec", "--quiet", "--no-tty", "--stream"}, more, environ("--env", env), []string{name, "--"}, args)
	return exec.CommandContext(ctx, m.program, full...)
}

func (m micro) Stop(ctx context.Context, name string) error { return do(ctx, m.program, "stop", name) }
func (m micro) Start(ctx context.Context, name string) error {
	return do(ctx, m.program, "start", name)
}
func (m micro) Remove(ctx context.Context, name string) error {
	return do(ctx, m.program, "rm", "--force", name)
}
func (m micro) List(ctx context.Context) ([]string, error) {
	out, err := read(ctx, m.program, "ls", "--quiet")
	return strings.Fields(out), err
}

func (m micro) Awake(ctx context.Context) ([]string, error) {
	out, err := read(ctx, m.program, "ls", "--quiet", "--running")
	return strings.Fields(out), err
}

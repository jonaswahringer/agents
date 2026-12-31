package box

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// apple is Apple's container: one small Linux machine for each sandbox.
type apple struct{ program string }

func init() { Tools["apple"] = apple{lookup("CONTAINER", "container")} }

func (apple) Name() string { return "Apple container" }

func (a apple) Create(ctx context.Context, name string, spec Spec) error {
	return do(ctx, a.program, "run", "--detach", "--name", name, "--network", "none", "--init",
		"--cpus", fmt.Sprint(spec.CPUs), "--memory", fmt.Sprintf("%dM", spec.MemoryMB), spec.Image, "sleep", "infinity")
}

func (a apple) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	full := slices.Concat([]string{"exec", "--interactive"}, environ("--env", env), []string{name}, args)
	return exec.CommandContext(ctx, a.program, full...)
}

func (a apple) Stop(ctx context.Context, name string) error {
	return do(ctx, a.program, "stop", "--time", "2", name)
}
func (a apple) Start(ctx context.Context, name string) error {
	return do(ctx, a.program, "start", name)
}
func (a apple) Remove(ctx context.Context, name string) error {
	return do(ctx, a.program, "delete", "--force", name)
}
func (a apple) List(ctx context.Context) ([]string, error) {
	out, err := read(ctx, a.program, "list", "--all", "--quiet")
	return strings.Fields(out), err
}

// Root is Command for the root user of the sandbox.
func (a apple) Root(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	full := slices.Concat([]string{"exec", "--interactive", "--user", "root"}, environ("--env", env), []string{name}, args)
	return exec.CommandContext(ctx, a.program, full...)
}

func (a apple) Awake(ctx context.Context) ([]string, error) {
	out, err := read(ctx, a.program, "list", "--quiet")
	return strings.Fields(out), err
}

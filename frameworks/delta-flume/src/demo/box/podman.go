package box

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// podman is for a Linux server without virtualisation. The sandbox shares the
// server's kernel, unless gVisor stands in between: it answers the programs
// itself, so they hardly touch the real one.
type podman struct{ name, runtime string }

func init() {
	Tools["podman"] = podman{"Podman", ""}
	Tools["gvisor"] = podman{"Podman with gVisor", lookup("RUNSC", "runsc")}
}

func (p podman) Name() string { return p.name }

func (p podman) args(more ...string) []string {
	if p.runtime == "" {
		return append([]string{"podman"}, more...)
	}
	// gVisor then has only a network of its own, inside. Without the flag it
	// takes Podman's, where even 127.0.0.1 is missing. By itself it
	// also keeps new files in a layer that is gone after a stop.
	return append([]string{"podman", "--runtime", p.runtime, "--runtime-flag", "network=none", "--runtime-flag", "overlay2=none"}, more...)
}

func (p podman) Create(ctx context.Context, name string, spec Spec) error {
	return do(ctx, p.args("run", "--detach", "--name", name, "--pull", "never", "--network", "none", "--init",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "2048",
		"--cpus", fmt.Sprint(spec.CPUs), "--memory", fmt.Sprintf("%dm", spec.MemoryMB), "--memory-swap", fmt.Sprintf("%dm", spec.MemoryMB),
		"--label", "delta-flume=1", spec.Image, "sleep", "infinity")...)
}

func (p podman) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	full := slices.Concat(p.args("exec", "--interactive"), environ("--env", env), []string{name}, args)
	return exec.CommandContext(ctx, full[0], full[1:]...)
}

func (p podman) Stop(ctx context.Context, name string) error {
	return do(ctx, p.args("stop", "--time", "2", name)...)
}
func (p podman) Start(ctx context.Context, name string) error {
	return do(ctx, p.args("start", name)...)
}
func (p podman) Remove(ctx context.Context, name string) error {
	return do(ctx, p.args("rm", "--force", "--time", "1", name)...)
}
func (p podman) List(ctx context.Context) ([]string, error) {
	out, err := read(ctx, p.args("ps", "--all", "--format", "{{.Names}}")...)
	return strings.Fields(out), err
}

func (p podman) Awake(ctx context.Context) ([]string, error) {
	out, err := read(ctx, p.args("ps", "--format", "{{.Names}}")...)
	return strings.Fields(out), err
}

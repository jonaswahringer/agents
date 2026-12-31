package box

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/lock"
)

//go:embed gondolin.mjs
var holder []byte

// gondolin runs one small Linux machine for each sandbox. A machine lives as
// long as the program that made it, so one stays behind to hold it, and gon
// talks to that one.
type gondolin struct{ program, folder string }

func init() {
	home, _ := os.UserHomeDir() // not a temporary folder: it has the only copy of an agent's work
	Tools["gondolin"] = gondolin{lookup("GON", "gon"), lookup("GONDOLIN_HOME", filepath.Join(home, ".delta-flume", "gondolin"))}
}

func (gondolin) Name() string { return "Gondolin" }

func (g gondolin) file(name, kind string) string { return filepath.Join(g.folder, name+"."+kind) }

func (g gondolin) Create(ctx context.Context, name string, spec Spec) error {
	if err := os.MkdirAll(g.folder, 0o700); err != nil {
		return err
	}
	note := fmt.Sprintf("%s\n%d\n%d", spec.Image, spec.CPUs, spec.MemoryMB)
	if err := os.WriteFile(g.file(name, "spec"), []byte(note), 0o600); err != nil {
		return err
	}
	return g.Start(ctx, name)
}

// answers says whether the sandbox has a holder. The file of its socket can be
// one that a crash has left.
func (g gondolin) answers(name string) bool {
	conn, err := net.DialTimeout("unix", g.file(name, "sock"), time.Second)
	if err == nil {
		conn.Close()
	}
	return err == nil
}

func (g gondolin) Start(ctx context.Context, name string) error {
	// The holder has the lock as long as it lives, also while it cannot answer.
	var held *os.File
	for held == nil {
		if g.answers(name) {
			return nil
		}
		var err error
		if held, err = lock.Take(g.file(name, "lock")); errors.Is(err, lock.ErrHeld) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		} else if err != nil {
			return err
		}
	}
	defer held.Close()
	note, err := os.ReadFile(g.file(name, "spec"))
	if err != nil {
		return err
	}
	script := g.file(name, "mjs")
	if err := errors.Join(os.RemoveAll(g.file(name, "sock")), os.WriteFile(script, holder, 0o600)); err != nil {
		return err
	}
	args := slices.Concat([]string{script, name}, strings.Split(string(note), "\n"), []string{g.file(name, "sock")})
	if _, err := os.Stat(g.file(name, "qcow2")); err == nil {
		args = append(args, g.file(name, "qcow2"))
	}
	log, err := os.Create(g.file(name, "log"))
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command("node", args...)
	// It reads what comes from the machine, so it knows no secret of the node.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GONDOLIN_SDK=" + os.Getenv("GONDOLIN_SDK"), "HOME=" + g.folder, "TMPDIR=" + g.folder}
	cmd.Dir, cmd.Stdout, cmd.Stderr = g.folder, log, log
	cmd.ExtraFiles = []*os.File{held}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for !g.answers(name) {
		select {
		case <-ended:
			text, _ := os.ReadFile(g.file(name, "log"))
			return errors.New("it does not start: " + string(text))
		case <-ctx.Done():
			cmd.Process.Kill()
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil
}

type gonRequest struct {
	Args []string `json:"args,omitempty"`
	Env  []string `json:"env,omitempty"`
	Cwd  string   `json:"cwd,omitempty"`
	// Sleep and Close end the machine. Sleep keeps its disk in this file.
	Sleep string `json:"sleep,omitempty"`
	Close bool   `json:"close,omitempty"`
}

func (g gondolin) ask(ctx context.Context, name string, r gonRequest) *exec.Cmd {
	text, _ := json.Marshal(r)
	return exec.CommandContext(ctx, g.program, g.file(name, "sock"), string(text))
}

// Command runs as the image's user: Gondolin itself runs everything as root.
func (g gondolin) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	return g.ask(ctx, name, gonRequest{
		Args: append([]string{"/usr/bin/setpriv", "--reuid=1000", "--regid=1000", "--clear-groups", "--no-new-privs", "--"}, args...),
		Env:  append([]string{"PATH=" + path, "HOME=/home/node"}, env...), Cwd: "/work",
	})
}

func (g gondolin) Root(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	return g.ask(ctx, name, gonRequest{Args: args, Env: append([]string{"PATH=" + path}, env...), Cwd: "/work"})
}

const path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Stop can be cut off: the holder then goes on saving, and the next Stop waits
// for it.
func (g gondolin) Stop(ctx context.Context, name string) error {
	return g.end(ctx, name, gonRequest{Sleep: g.file(name, "qcow2")})
}

func (g gondolin) end(ctx context.Context, name string, how gonRequest) error {
	if out, err := g.ask(ctx, name, how).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

func (g gondolin) Remove(ctx context.Context, name string) error {
	if g.answers(name) {
		// Without its files nobody would find the machine again.
		if err := g.end(ctx, name, gonRequest{Close: true}); err != nil {
			return fmt.Errorf("the machine does not close: %w", err)
		}
	}
	files, err := filepath.Glob(g.file(name, "*"))
	for _, file := range files {
		err = errors.Join(err, os.Remove(file))
	}
	return err
}

func (g gondolin) List(ctx context.Context) (names []string, err error) {
	files, err := filepath.Glob(g.file("*", "spec"))
	for _, file := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(file), ".spec"))
	}
	return names, err
}

func (g gondolin) Awake(ctx context.Context) (names []string, err error) {
	all, err := g.List(ctx)
	return slices.DeleteFunc(all, func(name string) bool { return !g.answers(name) }), err
}

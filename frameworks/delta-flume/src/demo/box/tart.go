package box

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"
)

// tart is Tart: one macOS machine for each sandbox, for work that needs Xcode.
// Its images have Tart's guest agent, which runs the commands. Tart 2.43.0 cuts
// the pipe to the door after many small writes (its issue 1501); 2.42.0 does not.
type tart struct{ program string }

func init() { Tools["tart"] = tart{lookup("TART", "tart")} }

func (tart) Name() string { return "Tart" }

func (t tart) Create(ctx context.Context, name string, spec Spec) error {
	// When the disk gets full, a clone would delete downloaded images.
	if err := do(ctx, "env", "TART_NO_AUTO_PRUNE=1", t.program, "clone", spec.Image, name); err != nil {
		return err
	}
	if err := do(ctx, t.program, "set", name, "--cpu", fmt.Sprint(spec.CPUs), "--memory", fmt.Sprint(spec.MemoryMB)); err != nil {
		return err
	}
	return t.Start(ctx, name)
}

// Start returns when the machine answers. It then runs on without this program.
func (t tart) Start(ctx context.Context, name string) error {
	// Tart has no way to say "no network". Its network card gets a cable whose
	// other end nobody reads. Tart itself holds that end too, so it stays.
	cable, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return err
	}
	card, end := os.NewFile(uintptr(cable[0]), "card"), os.NewFile(uintptr(cable[1]), "end")
	defer card.Close()
	defer end.Close()
	said, err := os.CreateTemp("", "tart-*")
	if err != nil {
		return err
	}
	defer said.Close()
	defer os.Remove(said.Name())
	// By default the machine would also share the clipboard and the microphone.
	cmd := exec.Command(t.program, "run", "--no-graphics", "--no-clipboard", "--no-audio", "--no-usb-accessories", "--net-fd=3", name)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.ExtraFiles = "/", said, said, []*os.File{card, end}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for {
		try, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := t.Command(try, name, nil, "/usr/bin/true").Run()
		cancel()
		if err == nil {
			return nil
		}
		select {
		case err := <-ended:
			said.Seek(0, io.SeekStart)
			why, _ := io.ReadAll(io.LimitReader(said, 4096))
			return fmt.Errorf("the machine ended: %w: %s", err, bytes.TrimSpace(why))
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (t tart) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	full := slices.Concat([]string{"exec", "-i", name, "/usr/bin/env"}, env, args)
	return exec.CommandContext(ctx, t.program, full...)
}

// Stop cuts the power, as Tart does, so what was written must be on the disk.
func (t tart) Stop(ctx context.Context, name string) error {
	brief, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	t.Command(brief, name, nil, "/bin/sync").Run() // a stuck machine must stop too
	return do(ctx, t.program, "stop", "--timeout", "5", name)
}

func (t tart) Remove(ctx context.Context, name string) error {
	do(ctx, t.program, "stop", "--timeout", "2", name) // an error if it sleeps
	return do(ctx, t.program, "delete", name)
}

func (t tart) List(ctx context.Context) ([]string, error) { return t.list(ctx, false) }

func (t tart) Awake(ctx context.Context) ([]string, error) { return t.list(ctx, true) }

func (t tart) list(ctx context.Context, awake bool) (names []string, err error) {
	out, err := read(ctx, t.program, "list", "--source", "local", "--format", "json")
	if err != nil {
		return nil, err
	}
	var all []struct {
		Name    string
		Running bool
	}
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return nil, err
	}
	for _, m := range all {
		if m.Running || !awake {
			names = append(names, m.Name)
		}
	}
	return names, nil
}

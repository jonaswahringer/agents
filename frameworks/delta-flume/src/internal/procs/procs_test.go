package procs

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestClear(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	folder, sibling := filepath.Join(parent, "unit"), filepath.Join(parent, "unit-2")
	for _, dir := range []string{folder + "/repo", sibling} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log, err := os.Create(filepath.Join(folder, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	start := func(dir string, out *os.File) *exec.Cmd {
		cmd := exec.Command("sleep", "100")
		cmd.Dir, cmd.SysProcAttr = dir, &syscall.SysProcAttr{Setsid: true}
		if out != nil {
			cmd.Stdout = out
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	in, printing, other := start(folder+"/repo", nil), start("/", log), start(sibling, nil)
	left := make(chan error, 2)
	for _, cmd := range []*exec.Cmd{in, printing} {
		go func() { left <- cmd.Wait() }()
	}
	if err := Clear(folder); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-left; err == nil {
			t.Error("a process ended by itself")
		}
	}
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("a process in another folder is gone: %v", err)
	}
	other.Process.Kill()
	other.Wait()
}

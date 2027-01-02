package wall

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// sandbox is bubblewrap, which Claude Code needs on Linux too. In its
// arguments, a later mount lies on top of an earlier one.
func (w Wall) sandbox(folder string) ([]string, error) {
	program, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, errors.New("bubblewrap is not installed on this machine, or bwrap is not on the PATH")
	}
	args := []string{
		program, "--die-with-parent", "--unshare-user", "--unshare-net", "--unshare-pid", "--unshare-ipc",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		// The sockets of services are here, and some start a program for anyone
		// who asks.
		"--tmpfs", "/run",
	}
	mount := func(how string, paths []string) {
		for _, path := range present(paths) {
			if args = append(args, how, path); how != "--tmpfs" {
				args = append(args, path)
			}
		}
	}
	closed := w.stillClosed()
	mount("--tmpfs", closed)
	mount("--ro-bind", w.Open)
	mount("--bind", w.Writable)
	// Only now, because the folders to mount on had to be made in them. A
	// command that could write here would believe that its files are kept.
	for _, path := range append(closed, "/run") {
		args = append(args, "--remount-ro", path)
	}
	return append(args, "--chdir", folder, "--"), nil
}

// stillClosed are the closed folders that are not in an open one. One that is
// in an open folder can be used again, so there is nothing to mount.
func (w Wall) stillClosed() []string {
	open := slices.Concat(w.Open, w.Writable)
	return slices.DeleteFunc(present(w.Closed), func(path string) bool {
		return slices.ContainsFunc(open, func(folder string) bool {
			way, err := filepath.Rel(folder, path)
			return err == nil && filepath.IsLocal(way)
		})
	})
}

// present are the paths that are on this machine, each one once, and a folder
// before what is in it.
func present(paths []string) []string {
	paths = slices.Clone(paths)
	slices.Sort(paths)
	return slices.DeleteFunc(slices.Compact(paths), func(path string) bool {
		_, err := os.Stat(path)
		return err != nil
	})
}

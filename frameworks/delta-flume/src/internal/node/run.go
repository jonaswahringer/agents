package node

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/lock"
)

// run works on one run until its agent is gone, and says why it ended. The
// server ignores that when the agent has said itself that it was finished.
func (n *Node) run(ctx context.Context, a *agent) (reason string) {
	place := n.place(a.Branch)
	held, err := place.claim(ctx)
	if err != nil {
		return "it could not start: " + err.Error()
	}
	defer held.Close()
	for try := 1; ; try++ {
		if err = n.prepare(ctx, a, place); err == nil {
			break
		}
		if try == tries {
			return "it could not start: " + err.Error()
		}
		n.Log.Warn("cannot prepare a run yet", "key", a.Key.String(), "try", try, "error", err)
		select {
		case <-ctx.Done():
			return errStopped.Error()
		case <-time.After(time.Duration(try) * pause):
		}
	}
	output, err := n.work(ctx, a, place, held)
	switch problem := n.Runner.Problem(output); {
	case a.said.Load():
		return "the agent said how it ended"
	case ctx.Err() != nil:
		return errStopped.Error()
	case problem != "":
		return "the agent stopped: " + problem
	case err != nil:
		return "the agent stopped: " + err.Error()
	}
	return "the agent stopped without saying that it was finished"
}

const (
	// tries is how often a run is prepared, because origin can be away for a
	// moment, and pause how much longer each wait between two is.
	tries = 3
	pause = 15 * time.Second
)

// grace is how long an agent gets to end by itself when it is stopped.
var grace = 10 * time.Second

// work starts the agent, waits for its end and returns what it printed.
func (n *Node) work(ctx context.Context, a *agent, place place, held *os.File) (output []byte, err error) {
	log, err := os.OpenFile(place.log(), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	from, err := log.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	read, write := n.folders(a, place)
	cmd, err := n.Runner.Command(Job{
		Folder: place.folder, Repo: place.repo(), Task: a.Task, Update: a.Update,
		Env: n.env(a, place), Temp: place.tmp(), MayRead: read, MayWrite: write, Address: n.address,
	})
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.ExtraFiles = []*os.File{held} // so the lock lasts as long as the agent
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	err = os.WriteFile(place.pid(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	if err != nil {
		kill(cmd.Process.Pid)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case failed := <-ended:
		err = errors.Join(err, failed)
	case <-ctx.Done():
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(grace):
		}
		err = errStopped
	}
	kill(cmd.Process.Pid) // whatever the agent has left running
	output, readErr := io.ReadAll(io.NewSectionReader(log, from, maxOutput))
	return output, errors.Join(err, readErr)
}

const maxOutput = 256 << 20

// kill ends every process of an agent's group.
func kill(group int) { syscall.Kill(-group, syscall.SIGKILL) }

// place is a unit's folder on this machine. It stays from one run to the next,
// so an agent finds its work again.
//
// Once an agent has worked in repo, git must not run there outside the
// sandbox: the agent may have made a .git of its own, whose settings run a
// command.
type place struct{ folder string }

func (n *Node) runs() string { return filepath.Join(n.Folder, "runs") }

func (n *Node) place(branch string) place {
	name := strings.ReplaceAll(strings.TrimPrefix(branch, "vessel/"), "/", "_")
	return place{filepath.Join(n.runs(), name)}
}

func (p place) lock() string  { return filepath.Join(p.folder, "lock") }
func (p place) pid() string   { return filepath.Join(p.folder, "pid") }
func (p place) log() string   { return filepath.Join(p.folder, "log") }
func (p place) repo() string  { return filepath.Join(p.folder, "repo") }
func (p place) tmp() string   { return filepath.Join(p.folder, "tmp") }
func (p place) cache() string { return filepath.Join(p.folder, "cache") }

// claim takes the folder. An agent that a crashed node has left there is
// stopped first.
func (p place) claim(ctx context.Context) (*os.File, error) {
	for try := 0; ; try++ {
		held, err := lock.Take(p.lock())
		if err == nil {
			return held, nil
		}
		if !errors.Is(err, lock.ErrHeld) {
			return nil, err
		}
		if try == 50 {
			return nil, errors.New("an earlier agent is still in its folder")
		}
		// The lock is held, so the number is still that agent's.
		if text, err := os.ReadFile(p.pid()); err == nil {
			if pid, err := strconv.Atoi(string(text)); err == nil && pid > 1 {
				kill(pid)
			}
		}
		select {
		case <-ctx.Done():
			return nil, errStopped
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// keep is how long a folder stays after its last run.
const keep = 30 * 24 * time.Hour

// sweep removes the folders that no run has used since a time.
func sweep(runs string, since time.Time) error {
	all, err := os.ReadDir(runs)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, one := range all {
		p := place{filepath.Join(runs, one.Name())}
		info, err := os.Stat(p.log())
		if err != nil || info.ModTime().After(since) {
			continue
		}
		held, err := lock.Take(p.lock())
		if err != nil {
			continue // in use
		}
		// Go's module cache is read-only, and so cannot be removed as it is.
		filepath.WalkDir(p.cache(), func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(path, 0o700)
			}
			return nil
		})
		failed = append(failed, os.RemoveAll(p.folder), held.Close())
	}
	return errors.Join(failed...)
}

// install puts this program into the node's folder under the name flume, for
// the agents. They cannot read the folder it is in now.
func install(folder string) (bin string, err error) {
	bin = filepath.Join(folder, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	from, err := os.Open(self)
	if err != nil {
		return "", err
	}
	defer from.Close()
	to, err := os.CreateTemp(bin, "new-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(to.Name())
	_, err = io.Copy(to, from)
	if err := errors.Join(err, to.Chmod(0o700), to.Close()); err != nil {
		return "", fmt.Errorf("install flume for the agents: %w", err)
	}
	return bin, errors.Join(os.Rename(to.Name(), filepath.Join(bin, "flume")), installForMac(bin))
}

// installForMac puts two programs in front of Apple's, which do not work in a
// sandbox. Its git is a stand-in that looks for the real one each time, and
// complains when it cannot leave a note about that. Its mktemp uses a folder
// that all programs share, and not TMPDIR.
func installForMac(bin string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(bin, "mktemp"), []byte(mktemp), 0o700); err != nil {
		return err
	}
	real, err := exec.Command("xcrun", "--find", "git").Output()
	if err != nil {
		return nil // without Apple's tools, git comes from somewhere else
	}
	link := filepath.Join(bin, "git")
	if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(strings.TrimSpace(string(real)), link)
}

const mktemp = `#!/bin/sh
# Without a template of its own, a temporary file goes into TMPDIR.
for arg; do
  case $arg in -d | -q | -u | -dq | -qd) ;; *) exec /usr/bin/mktemp "$@" ;; esac
done
exec /usr/bin/mktemp "$@" "$TMPDIR/tmp.XXXXXXXXXX"
`

// author is whom the commits are from: the user, as git knows them here.
func author(ctx context.Context) []string {
	get := func(name, or string) string {
		out, err := exec.CommandContext(ctx, "git", "config", "--global", "--includes", "--get", name).Output()
		if text := strings.TrimSpace(string(out)); err == nil && text != "" {
			return text
		}
		return or
	}
	name, email := get("user.name", "delta-flume"), get("user.email", "delta-flume@localhost")
	return []string{
		"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email,
	}
}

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
	defer func() {
		if err := place.clear(); err != nil {
			n.Log.Warn("cannot stop everything that the agent left", "key", a.Key.String(), "error", err)
		}
	}()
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
	watched, giveUp := context.WithCancelCause(ctx)
	defer giveUp(nil)
	go watch(watched, giveUp, place.log(), n.Silence, time.Duration(a.Allowance)*minute)
	output, err := n.work(watched, a, place, held)
	switch problem := n.Runner.Problem(output); {
	case a.hasSaid():
		return "the agent said how it ended"
	case ctx.Err() != nil:
		return errStopped.Error()
	case watched.Err() != nil:
		return context.Cause(watched).Error()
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
		Folder: place.folder, Repo: place.repo(), Task: a.Task, Update: a.Update + place.missing(),
		Env: n.env(a, place), Temp: place.tmp(), MayRead: read, MayWrite: write, Private: n.Private,
		Reach: []string{n.address, n.packages}, ReadsWeb: a.ReadsWeb,
	})
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it has no terminal, even when the node has one
	cmd.ExtraFiles = []*os.File{held}                    // so the lock lasts as long as the agent
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	os.Remove(place.notes()) // the agent knows now
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err = <-ended:
	case <-ctx.Done():
		syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(grace):
		}
		err = errStopped
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	output, readErr := io.ReadAll(io.NewSectionReader(log, from, maxOutput))
	return output, errors.Join(err, readErr)
}

const maxOutput = 256 << 20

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

// branchOf is the branch of the unit whose folder has this name. The parts of a
// branch have no _ of their own, see unit.Key.Branch.
func branchOf(name string) string { return "vessel/" + strings.ReplaceAll(name, "_", "/") }

func (p place) lock() string  { return filepath.Join(p.folder, "lock") }
func (p place) log() string   { return filepath.Join(p.folder, "log") }
func (p place) repo() string  { return filepath.Join(p.folder, "repo") }
func (p place) cache() string { return filepath.Join(p.folder, "cache") }

// claim takes the folder, and ends what is still running there: an agent that
// a crashed node has left, or something that such an agent has started.
func (p place) claim(ctx context.Context) (*os.File, error) {
	for try := 0; ; try++ {
		held, err := lock.Take(p.lock())
		if err == nil {
			if err := p.clear(); err != nil {
				held.Close()
				return nil, err
			}
			return held, nil
		}
		if !errors.Is(err, lock.ErrHeld) {
			return nil, err
		}
		if try == 50 {
			return nil, errors.New("an earlier agent is still in its folder")
		}
		if err := p.clear(); err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, errStopped
		case <-time.After(100 * time.Millisecond):
		}
	}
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
	if err := replace(filepath.Join(bin, "mktemp"), mktemp); err != nil {
		return err
	}
	real, err := exec.Command("xcrun", "--find", "git").Output()
	if err != nil {
		return nil // without Apple's tools, git comes from somewhere else
	}
	// It is not a link, because git looks for its other programs next to the
	// path that it was called by.
	git := fmt.Sprintf("#!/bin/sh\nexec '%s' \"$@\"\n", strings.TrimSpace(string(real)))
	return replace(filepath.Join(bin, "git"), git)
}

// replace writes a program. It does not write through a link that is there.
func replace(path, text string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o700)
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

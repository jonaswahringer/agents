// Package repo keeps clones of repositories, and is the one place that runs
// git.
package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Clone is a clone that only this program uses. It has no files checked out.
type Clone struct {
	Origin, Folder string
	// busy is held while the clone is made or fetched: two git commands that
	// do so at once get in each other's way.
	busy sync.Mutex
	// fetched is when the last fetch began, and failed is how it went.
	fetched time.Time
	failed  error

	// files are the ones read since the last fetch, by name.
	reading sync.Mutex
	files   map[string]file
}

// file is what reading one gave.
type file struct {
	text []byte
	err  error
}

// New returns the clone of origin in a folder. Ready makes it.
func New(origin, folder string) *Clone {
	return &Clone{Origin: origin, Folder: folder, files: map[string]file{}}
}

// Refresh makes the clone if it is not there, and fetches.
func (c *Clone) Refresh(ctx context.Context) error {
	if err := c.Ready(ctx); err != nil {
		return err
	}
	return c.Fetch(ctx)
}

// DefaultBranch is origin's, as last fetched.
const DefaultBranch = "refs/remotes/origin/HEAD"

// Ready makes the clone if it is not there, or is of another repository.
func (c *Clone) Ready(ctx context.Context) error {
	c.busy.Lock()
	defer c.busy.Unlock()
	if _, err := os.Stat(c.Folder); err == nil {
		if from, err := Git(ctx, c.Folder, Quick, "config", "--get", "remote.origin.url"); err == nil && strings.TrimSpace(from) == c.Origin {
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// It is made next to its place and moved there when it is complete, so a
	// clone that was cut off is never used.
	half := c.Folder + ".new"
	if err := errors.Join(os.RemoveAll(half), os.MkdirAll(half, 0o700)); err != nil {
		return err
	}
	defer os.RemoveAll(half)
	for _, args := range [][]string{
		{"init", "--quiet", "--bare"},
		{"remote", "add", "origin", c.Origin},
	} {
		if _, err := Git(ctx, half, Quick, args...); err != nil {
			return err
		}
	}
	if err := update(ctx, half, Slow); err != nil {
		return err
	}
	if err := os.RemoveAll(c.Folder); err != nil {
		return err
	}
	return os.Rename(half, c.Folder)
}

// Read returns a file from the default branch, as last fetched. It returns
// os.ErrNotExist when the branch does not have it.
func (c *Clone) Read(ctx context.Context, name string) ([]byte, error) {
	c.reading.Lock()
	defer c.reading.Unlock()
	known, ok := c.files[name]
	if !ok {
		known.text, known.err = c.show(ctx, name)
		if ctx.Err() == nil { // or it may only have failed because the caller left
			c.files[name] = known
		}
	}
	return known.text, known.err
}

// List returns the paths of the files below a folder of the default branch, as
// last fetched.
func (c *Clone) List(ctx context.Context, folder string) ([]string, error) {
	out, err := Git(ctx, c.Folder, Quick, "ls-tree", "--full-tree", "--name-only", "-r", "-z", DefaultBranch, "--", folder+"/")
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), err
}

func (c *Clone) show(ctx context.Context, name string) ([]byte, error) {
	found, err := Git(ctx, c.Folder, Quick, "ls-tree", "--full-tree", "--name-only", DefaultBranch, "--", name)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(found) == "" {
		return nil, os.ErrNotExist
	}
	text, err := Git(ctx, c.Folder, Quick, "show", DefaultBranch+":"+name)
	return []byte(text), err
}

// Fetch gets what is new on origin. Callers that wait here together share one
// fetch, so nobody waits for more than the one that is running and the next.
func (c *Clone) Fetch(ctx context.Context) error {
	asked := time.Now()
	c.busy.Lock()
	defer c.busy.Unlock()
	if !c.fetched.After(asked) {
		c.fetched = time.Now()
		// It goes on when this caller hangs up, because others wait for it.
		c.failed = update(context.WithoutCancel(ctx), c.Folder, Quick)
		c.reading.Lock()
		clear(c.files)
		c.reading.Unlock()
	}
	return c.failed
}

// update brings a clone's branches up to date, and which one is the default.
func update(ctx context.Context, folder string, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, limit) // for both together
	defer cancel()
	_, failed := Git(ctx, folder, limit, "fetch", "--quiet", "--prune", "origin")
	if _, err := Git(ctx, folder, limit, "remote", "set-head", "origin", "--auto"); err != nil {
		return errors.Join(failed, fmt.Errorf("find the default branch: %w", err))
	}
	return failed
}

const (
	// Quick is how long most git commands may take.
	Quick = 20 * time.Second
	// Slow is for the first fetch of a project.
	Slow = 10 * time.Minute
)

// Git runs one git command in a folder. It never asks for a password.
func Git(ctx context.Context, folder string, limit time.Duration, args ...string) (string, error) {
	return git(ctx, folder, limit, "", args...)
}

func git(ctx context.Context, folder string, limit time.Duration, input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, args...)...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	// The folder alone says which repository it is. In a git hook, for example,
	// these name another one.
	env := slices.DeleteFunc(os.Environ(), func(one string) bool {
		name, _, _ := strings.Cut(one, "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX"}, name)
	})
	cmd.Env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		// No other protocols: some of them run a command.
		"GIT_ALLOW_PROTOCOL=file:git:http:https:ssh",
	)
	if os.Getenv("GIT_SSH_COMMAND") == "" && !ownSSH() {
		// ssh asks on the terminal by itself, unless it is told not to.
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -oBatchMode=yes")
	}
	// Git starts helpers, which can go on without it. So all of them are stopped.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Git removes its lock files when it is asked to stop, not when it is killed.
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	// A helper can hold git's output open after git is gone.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil && cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = errors.New("it took too long")
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// ownSSH says whether the user has told git which ssh command to use, such as
// one with a key of its own.
var ownSSH = sync.OnceValue(func() bool {
	return exec.Command("git", "config", "--global", "--includes", "--get", "core.sshCommand").Run() == nil
})

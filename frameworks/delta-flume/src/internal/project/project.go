// Package project knows the projects flume works for and the vessel instances
// each one has.
package project

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Projects are the projects flume knows.
//
// Instances are read from the default branch as origin has it, and not from
// the files in the folder: those can be on any branch, and an instance counts
// once it is merged.
type Projects struct{ clones map[string]*clone }

// clone is one project's clone on this machine.
type clone struct {
	folder string
	// fetching is held during a fetch: two at once get in each other's way.
	fetching sync.Mutex
	// fetched is when the last fetch began, and failed is how it went.
	fetched time.Time
	failed  error
}

// New returns the projects that have a clone in folders, by name.
func New(folders map[string]string) *Projects {
	p := &Projects{clones: map[string]*clone{}}
	for name, folder := range folders {
		p.clones[name] = &clone{folder: folder}
	}
	return p
}

// ErrUnknown is in the error for a key that names a project or an instance
// that does not exist.
var ErrUnknown = errors.New("unknown")

// Check says which folders cannot be used, and why.
func (p *Projects) Check(ctx context.Context) error {
	var wrong []error
	for _, name := range slices.Sorted(maps.Keys(p.clones)) {
		folder := p.clones[name].folder
		if _, err := git(ctx, folder, "rev-parse", "--verify", "--quiet", defaultBranch+"^{commit}"); err != nil {
			wrong = append(wrong, fmt.Errorf("project %s: %s is not a git clone that knows its default branch (try: git -C %s remote set-head origin --auto): %w", name, folder, folder, err))
		}
	}
	return errors.Join(wrong...)
}

// Find returns nil when the instance that owns the key exists. When it is not
// there it fetches once, because it may have been merged since.
func (p *Projects) Find(ctx context.Context, key unit.Key) error {
	c, ok := p.clones[key.Project]
	if !ok {
		return fmt.Errorf("%w project %q: flume knows %s", ErrUnknown, key.Project, p.names())
	}
	file := ".delta-flume/vessels/" + key.Vessel + "/" + key.Instance + ".md"
	found, err := c.has(ctx, file)
	if err != nil || found {
		return err
	}
	failed := c.fetch(ctx)
	// A fetch can fail over some other branch and still bring this one.
	if found, err = c.has(ctx, file); err != nil || found {
		return err
	}
	if failed != nil {
		return fmt.Errorf("look for a new %s in project %s: %w", file, key.Project, failed)
	}
	return fmt.Errorf("%w vessel instance %s/%s: project %s has no %s on its default branch",
		ErrUnknown, key.Vessel, key.Instance, key.Project, file)
}

func (p *Projects) names() string {
	if len(p.clones) == 0 {
		return "no projects yet"
	}
	return strings.Join(slices.Sorted(maps.Keys(p.clones)), ", ")
}

const defaultBranch = "refs/remotes/origin/HEAD"

// has says whether a file is on the default branch, as last fetched.
func (c *clone) has(ctx context.Context, file string) (bool, error) {
	out, err := git(ctx, c.folder, "ls-tree", "--full-tree", "--name-only", defaultBranch, "--", file)
	return strings.TrimSpace(out) != "", err
}

// fetch gets what is new on origin. Callers that wait here together share one
// fetch, so nobody waits for more than the one that is running and the next.
func (c *clone) fetch(ctx context.Context) error {
	asked := time.Now()
	c.fetching.Lock()
	defer c.fetching.Unlock()
	if !c.fetched.After(asked) {
		c.fetched = time.Now()
		// It goes on when this caller hangs up, because others wait for it.
		_, c.failed = git(context.WithoutCancel(ctx), c.folder, "fetch", "--quiet", "origin")
	}
	return c.failed
}

// limit is how long one git command may take.
const limit = 20 * time.Second

// git runs one git command in a folder. It never asks for a password.
func git(ctx context.Context, folder string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	// Git removes its lock files when it is asked to stop, not when it is killed.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	// A helper that git started can hold its output open after git is gone.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

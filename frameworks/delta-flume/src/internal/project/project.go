// Package project knows the projects delta-flume works in and the vessel instances
// each one has.
package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// Project is a repository that delta-flume works in.
type Project struct {
	// Name is how keys refer to the project.
	Name string `json:"name"`
	// Repo is where the project is cloned from, in any form git takes.
	Repo string `json:"repo"`
}

// Store remembers the projects. See store.DB.
type Store interface {
	// AddProject saves a project, and fails with ErrTaken when its name is
	// used for another repository.
	AddProject(ctx context.Context, p Project) error
	Projects(ctx context.Context) ([]Project, error)
}

// Projects are the projects delta-flume knows. It has its own clone of each,
// so it never touches the ones you work in.
//
// Instances are read from the default branch as origin has it: an instance
// counts once it is merged.
type Projects struct {
	folder string
	store  Store

	mu     sync.Mutex
	clones map[string]*clone
}

// clone is one project's clone on this machine. It has no files checked out.
type clone struct {
	repo, folder string
	// busy is held while the clone is made or fetched: two git commands that
	// do so at once get in each other's way.
	busy sync.Mutex
	// fetched is when the last fetch began, and failed is how it went.
	fetched time.Time
	failed  error

	// files are the ones read since the last fetch, by name.
	reading sync.Mutex
	files   map[string]file

	// refreshing is held by the one refresh that a clone has at a time.
	refreshing sync.Mutex
}

// file is what reading one gave.
type file struct {
	text []byte
	err  error
}

// New returns the projects in a store, with their clones in a folder.
func New(folder string, store Store) *Projects {
	return &Projects{folder: folder, store: store, clones: map[string]*clone{}}
}

var (
	// ErrUnknown is in the error for a key that names a project or an instance
	// that does not exist.
	ErrUnknown = errors.New("unknown")
	// ErrTaken: the name belongs to another repository.
	ErrTaken = errors.New("taken")
	// ErrInvalid is in the error for a project that cannot be added.
	ErrInvalid = errors.New("invalid project")
	// ErrInstance is in the error for an instance file with a mistake in it.
	ErrInstance = errors.New("invalid vessel instance")
)

// Add clones a project and remembers it. A project that is there already is
// only cloned again if its clone is gone.
func (p *Projects) Add(ctx context.Context, one Project) error {
	if !unit.ValidName(one.Name) {
		return fmt.Errorf("%w: the name %q must be lower case, such as tiro", ErrInvalid, one.Name)
	}
	if strings.TrimSpace(one.Repo) == "" || strings.HasPrefix(one.Repo, "-") {
		return fmt.Errorf("%w: %q is not a repository to clone from", ErrInvalid, one.Repo)
	}
	if holdsSecret(one.Repo) {
		// The address is not in the error, because it would end up in a log.
		return fmt.Errorf("%w: leave the login out of the repository's address; git finds it with a credential helper", ErrInvalid)
	}
	all, err := p.store.Projects(ctx)
	if err != nil {
		return err
	}
	for _, known := range all {
		if known == one {
			if err := p.clone(one).ready(ctx); err != nil { // makes a lost clone again
				return fmt.Errorf("clone project %s: %w", one.Name, err)
			}
			return nil
		}
		if known.Name == one.Name {
			return fmt.Errorf("%w: project %s is already %s", ErrTaken, known.Name, known.Repo)
		}
	}
	// It is cloned before it is remembered, so a repository that cannot be
	// reached is noticed here and not by the first trigger.
	c := p.clone(one)
	if err := c.ready(ctx); err != nil {
		p.forget(one.Name)
		return fmt.Errorf("%w: clone %s: %w", ErrInvalid, one.Repo, err)
	}
	return p.store.AddProject(ctx, one)
}

// holdsSecret says whether an address has a login in it, or may have one. A
// name alone is a secret over https, where it can be a token.
func holdsSecret(repo string) bool {
	scheme, rest, ok := strings.Cut(repo, "://")
	if !ok {
		return false // a folder, or git@host:path
	}
	u, err := url.Parse(repo)
	if err != nil {
		return strings.Contains(rest, "@")
	}
	_, password := u.User.Password()
	web := strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")
	return password || web && u.User != nil
}

// List returns every project, ordered by name.
func (p *Projects) List(ctx context.Context) ([]Project, error) { return p.store.Projects(ctx) }

// Find reads the vessel instance that owns a key. When it cannot, it
// fetches once, because a new version may have been merged since.
func (p *Projects) Find(ctx context.Context, key unit.Key) (i vessel.Instance, err error) {
	c, err := p.known(ctx, key.Project)
	if err != nil {
		return i, err
	}
	if err := c.ready(ctx); err != nil {
		return i, fmt.Errorf("clone project %s: %w", key.Project, err)
	}
	// After any error a fetch can help: the file may be new, or corrected, and
	// git finds the default branch again if it had lost it.
	if i, err = c.instance(ctx, key); err == nil {
		return i, nil
	}
	failed := c.fetch(ctx)
	// A fetch can fail over some other branch and still bring this one.
	i, err = c.instance(ctx, key)
	if err != nil && failed != nil {
		return i, fmt.Errorf("look for a new %s in project %s: %w", instanceFile(key), key.Project, failed)
	}
	return i, err
}

// Instance reads the vessel instance that owns a key, as last fetched. It
// never waits for origin.
func (p *Projects) Instance(ctx context.Context, key unit.Key) (i vessel.Instance, err error) {
	c, err := p.known(ctx, key.Project)
	if err != nil {
		return i, err
	}
	return c.instance(ctx, key)
}

func instanceFile(key unit.Key) string {
	return ".delta-flume/vessels/" + key.Vessel + "/" + key.Instance + ".md"
}

func (c *clone) instance(ctx context.Context, key unit.Key) (i vessel.Instance, err error) {
	name := instanceFile(key)
	file, err := c.read(ctx, name)
	if errors.Is(err, os.ErrNotExist) {
		return i, fmt.Errorf("%w vessel instance %s/%s: project %s has no %s on its default branch",
			ErrUnknown, key.Vessel, key.Instance, key.Project, name)
	}
	if err != nil {
		return i, err
	}
	i, err = vessel.ParseInstance(file)
	if err == nil && i.Vessel.Type != key.Vessel {
		err = fmt.Errorf("it says vessel %s, and its folder says %s", i.Vessel, key.Vessel)
	}
	if err != nil {
		return i, fmt.Errorf("%w: %s in project %s: %w", ErrInstance, name, key.Project, err)
	}
	return i, nil
}

// KeepFresh fetches every project again and again until ctx ends, so that
// what was merged since counts. A slow project does not hold up the others.
// It tells failed about every fetch that did not work.
func (p *Projects) KeepFresh(ctx context.Context, every time.Duration, failed func(error)) {
	for {
		all, err := p.store.Projects(ctx)
		if err != nil {
			failed(err)
		}
		for _, one := range all {
			if c := p.clone(one); c.refreshing.TryLock() {
				go func() {
					defer c.refreshing.Unlock()
					if err := c.refresh(ctx); err != nil {
						failed(fmt.Errorf("fetch project %s: %w", one.Name, err))
					}
				}()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (c *clone) refresh(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	return c.fetch(ctx)
}

// known is the clone of a project that has been added.
func (p *Projects) known(ctx context.Context, name string) (*clone, error) {
	all, err := p.store.Projects(ctx)
	if err != nil {
		return nil, err
	}
	for _, one := range all {
		if one.Name == name {
			return p.clone(one), nil
		}
	}
	// The names of the others are not for every caller.
	return nil, fmt.Errorf("%w project %q; see them with: delta-flume project list", ErrUnknown, name)
}

func (p *Projects) clone(one Project) *clone {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.clones[one.Name]
	if !ok || c.repo != one.Repo {
		c = &clone{repo: one.Repo, folder: filepath.Join(p.folder, one.Name+".git"), files: map[string]file{}}
		p.clones[one.Name] = c
	}
	return c
}

func (p *Projects) forget(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.clones, name)
}

const defaultBranch = "refs/remotes/origin/HEAD"

// ready makes the clone if it is not there, or is of another repository.
func (c *clone) ready(ctx context.Context) error {
	c.busy.Lock()
	defer c.busy.Unlock()
	if _, err := os.Stat(c.folder); err == nil {
		if from, err := git(ctx, c.folder, quick, "config", "--get", "remote.origin.url"); err == nil && strings.TrimSpace(from) == c.repo {
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// It is made next to its place and moved there when it is complete, so a
	// clone that was cut off is never used.
	half := c.folder + ".new"
	if err := errors.Join(os.RemoveAll(half), os.MkdirAll(half, 0o700)); err != nil {
		return err
	}
	defer os.RemoveAll(half)
	for _, args := range [][]string{
		{"init", "--quiet", "--bare"},
		{"remote", "add", "origin", c.repo},
	} {
		if _, err := git(ctx, half, quick, args...); err != nil {
			return err
		}
	}
	if err := update(ctx, half, slow); err != nil {
		return err
	}
	if err := os.RemoveAll(c.folder); err != nil {
		return err
	}
	return os.Rename(half, c.folder)
}

// read returns a file from the default branch, as last fetched. It returns
// os.ErrNotExist when the branch does not have it.
func (c *clone) read(ctx context.Context, name string) ([]byte, error) {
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

func (c *clone) show(ctx context.Context, name string) ([]byte, error) {
	found, err := git(ctx, c.folder, quick, "ls-tree", "--full-tree", "--name-only", defaultBranch, "--", name)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(found) == "" {
		return nil, os.ErrNotExist
	}
	text, err := git(ctx, c.folder, quick, "show", defaultBranch+":"+name)
	return []byte(text), err
}

// fetch gets what is new on origin. Callers that wait here together share one
// fetch, so nobody waits for more than the one that is running and the next.
func (c *clone) fetch(ctx context.Context) error {
	asked := time.Now()
	c.busy.Lock()
	defer c.busy.Unlock()
	if !c.fetched.After(asked) {
		c.fetched = time.Now()
		// It goes on when this caller hangs up, because others wait for it.
		c.failed = update(context.WithoutCancel(ctx), c.folder, quick)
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
	_, failed := git(ctx, folder, limit, "fetch", "--quiet", "--prune", "origin")
	if _, err := git(ctx, folder, limit, "remote", "set-head", "origin", "--auto"); err != nil {
		return errors.Join(failed, fmt.Errorf("find the default branch: %w", err))
	}
	return failed
}

const (
	// quick is how long most git commands may take.
	quick = 20 * time.Second
	// slow is for the first fetch of a project.
	slow = 10 * time.Minute
)

// git runs one git command in a folder. It never asks for a password.
func git(ctx context.Context, folder string, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		// No other protocols: some of them run a command.
		"GIT_ALLOW_PROTOCOL=file:git:http:https:ssh",
	)
	if os.Getenv("GIT_SSH_COMMAND") == "" && !ownSSH() {
		// ssh asks on the terminal by itself, unless it is told not to.
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -oBatchMode=yes")
	}
	// Git removes its lock files when it is asked to stop, not when it is killed.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	// A helper that git started can hold its output open after git is gone.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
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

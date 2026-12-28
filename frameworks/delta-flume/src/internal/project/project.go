// Package project knows the projects delta-flume works in and the vessel instances
// each one has.
package project

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/repo"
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

// clone is one project's clone on this machine.
type clone struct {
	*repo.Clone
	// refreshing is held by the one refresh that it has at a time.
	refreshing sync.Mutex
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
			if err := p.clone(one).Ready(ctx); err != nil { // makes a lost clone again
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
	if err := c.Ready(ctx); err != nil {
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
	if err := c.Ready(ctx); err != nil {
		return i, fmt.Errorf("clone project %s: %w", key.Project, err)
	}
	// After any error a fetch can help: the file may be new, or corrected, and
	// git finds the default branch again if it had lost it.
	if i, err = c.instance(ctx, key); err == nil {
		return i, nil
	}
	failed := c.Fetch(ctx)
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

// Instance is a vessel instance and where it is.
type Instance struct {
	// Project and Name are its project, and its own name such as dependencies.
	Project, Name string
	vessel.Instance
}

// Key is the key of one of the instance's units.
func (i Instance) Key(subject string) unit.Key {
	return unit.Key{Vessel: i.Vessel.Type, Project: i.Project, Instance: i.Name, Subject: subject}
}

// Instances reads every vessel instance of every project, as last fetched. The
// ones it can read come back even with an error about the others.
func (p *Projects) Instances(ctx context.Context) (all []Instance, err error) {
	projects, err := p.store.Projects(ctx)
	if err != nil {
		return nil, err
	}
	var failed []error
	for _, one := range projects {
		c := p.clone(one)
		names, err := c.List(ctx, vesselFolder)
		if err != nil {
			failed = append(failed, fmt.Errorf("list the vessel instances of project %s: %w", one.Name, err))
		}
		for _, name := range names {
			parts := strings.Split(strings.TrimPrefix(name, vesselFolder+"/"), "/")
			if len(parts) != 2 || !strings.HasSuffix(name, ".md") {
				continue // such as the README next to the types
			}
			key := unit.Key{Vessel: parts[0], Project: one.Name, Instance: strings.TrimSuffix(parts[1], ".md")}
			i, err := c.instance(ctx, key)
			if err == nil && !unit.ValidName(key.Instance) {
				err = fmt.Errorf("%w: %s in project %s: its name must be lower case, such as docs.md", ErrInstance, name, one.Name)
			}
			if err != nil {
				failed = append(failed, err)
				continue
			}
			all = append(all, Instance{one.Name, key.Instance, i})
		}
	}
	return all, errors.Join(failed...)
}

// vesselFolder is where a project keeps its vessel instances.
const vesselFolder = ".delta-flume/vessels"

func instanceFile(key unit.Key) string {
	return vesselFolder + "/" + key.Vessel + "/" + key.Instance + ".md"
}

func (c *clone) instance(ctx context.Context, key unit.Key) (i vessel.Instance, err error) {
	name := instanceFile(key)
	file, err := c.Read(ctx, name)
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

// Refresh fetches every project once.
func (p *Projects) Refresh(ctx context.Context) error {
	all, err := p.store.Projects(ctx)
	failed := make([]error, len(all))
	var fetches sync.WaitGroup
	for i, one := range all {
		fetches.Go(func() {
			c := p.clone(one)
			c.refreshing.Lock()
			defer c.refreshing.Unlock()
			failed[i] = c.Refresh(ctx)
		})
	}
	fetches.Wait()
	return errors.Join(append(failed, err)...)
}

// KeepFresh fetches every project again and again until ctx ends, so that
// what was merged since counts. A slow project does not hold up the others.
// It tells failed about every fetch that did not work.
func (p *Projects) KeepFresh(ctx context.Context, every time.Duration, failed func(error)) {
	var fetches sync.WaitGroup
	defer fetches.Wait()
	for {
		all, err := p.store.Projects(ctx)
		if err != nil {
			failed(err)
		}
		for _, one := range all {
			if c := p.clone(one); c.refreshing.TryLock() {
				fetches.Go(func() {
					defer c.refreshing.Unlock()
					if err := c.Refresh(ctx); err != nil {
						failed(fmt.Errorf("fetch project %s: %w", one.Name, err))
					}
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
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
	if !ok || c.Origin != one.Repo {
		c = &clone{Clone: repo.New(one.Repo, filepath.Join(p.folder, one.Name+".git"))}
		p.clones[one.Name] = c
	}
	return c
}

func (p *Projects) forget(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.clones, name)
}

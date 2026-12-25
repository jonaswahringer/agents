package node

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jonaswahringer/delta-flume/src/internal/relay"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// clones are the node's clones of the projects. Agents can read them but not
// change them, and origin in an agent's checkout is the clone here.
type clones struct {
	folder string
	mu     *sync.Mutex
	all    map[string]*repo.Clone
}

func newClones(folder string) clones {
	return clones{filepath.Join(folder, "clones"), new(sync.Mutex), map[string]*repo.Clone{}}
}

func (c clones) of(origin, project string) *repo.Clone {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.all[origin] == nil {
		name := fmt.Sprintf("%s-%x.git", project, sha256.Sum256([]byte(origin)))[:len(project)+9]
		c.all[origin] = repo.New(origin, filepath.Join(c.folder, name+".git"))
	}
	return c.all[origin]
}

// prepare brings the clone up to date and makes the unit's checkout, unless an
// earlier run has made it.
func (n *Node) prepare(ctx context.Context, a *agent, place place) error {
	clone := n.clones.of(a.Repo, a.Key.Project)
	if err := clone.Refresh(ctx); err != nil {
		return err
	}
	if err := errors.Join(os.MkdirAll(place.tmp(), 0o700), os.MkdirAll(place.cache(), 0o700)); err != nil {
		return err
	}
	if _, err := os.Stat(place.repo()); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	main, err := repo.Git(ctx, clone.Folder, repo.Quick, "symbolic-ref", repo.DefaultBranch)
	if err != nil {
		return err
	}
	main = strings.TrimSpace(main)
	// It is made next to its place, so one that was cut off is never used.
	half := place.repo() + ".new"
	if err := errors.Join(os.RemoveAll(half), os.MkdirAll(half, 0o700)); err != nil {
		return err
	}
	defer os.RemoveAll(half)
	git := func(args ...string) error {
		_, err := repo.Git(ctx, half, repo.Slow, args...)
		return err
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"config", "remote.origin.url", clone.Folder},
		{"config", "--add", "remote.origin.fetch", "+refs/remotes/origin/*:refs/remotes/origin/*"},
		{"config", "--add", "remote.origin.fetch", "^" + repo.DefaultBranch},
		{"fetch", "--quiet", "origin"},
		{"symbolic-ref", repo.DefaultBranch, main},
	} {
		if err := git(args...); err != nil {
			return err
		}
	}
	// The branch is on origin when another machine had the unit before.
	start := "refs/remotes/origin/" + a.Branch
	if git("rev-parse", "--quiet", "--verify", start) != nil {
		start = main
	}
	if err := git("checkout", "--quiet", "--no-track", "-b", a.Branch, start); err != nil {
		return err
	}
	return os.Rename(half, place.repo())
}

// env is everything in the agent's environment. The node's own environment
// stays out of it, because it can hold secrets.
func (n *Node) env(a *agent, place place) []string {
	env := []string{
		"PATH=" + n.bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"TERM=dumb",
		"TMPDIR=" + place.tmp(),
		"DELTA_FLUME_AGENT=http://" + n.address,
		"DELTA_FLUME_PASS=" + a.pass,
		// The agent cannot read git's settings on this machine.
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		// These two cannot download anything by themselves. See relay.
		"GOPROXY=http://" + n.packages + relay.Go,
		"PIP_INDEX_URL=http://" + n.packages + relay.PyPI + "simple/", "PIP_TRUSTED_HOST=" + loopback,
	}
	for _, name := range []string{"HOME", "USER", "LOGNAME", "SHELL", "LANG", "LC_ALL"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	// Package managers keep their files in the home folder, which the agent
	// cannot use. Units do not share these, so none can spoil another's.
	for name, folder := range map[string]string{
		"XDG_CACHE_HOME": "xdg", "XDG_CONFIG_HOME": "config",
		"npm_config_cache": "npm", "npm_config_store_dir": "pnpm", "YARN_CACHE_FOLDER": "yarn", "BUN_INSTALL_CACHE_DIR": "bun",
		"GOCACHE": "go-build", "GOPATH": "go", "PIP_CACHE_DIR": "pip", "UV_CACHE_DIR": "uv",
		"CARGO_HOME": "cargo", "GEM_HOME": "gem", "BUNDLE_USER_HOME": "bundle",
	} {
		env = append(env, name+"="+filepath.Join(place.cache(), folder))
	}
	return append(env, n.author...)
}

// folders are the ones the agent can use besides its checkout.
func (n *Node) folders(a *agent, place place) (read, write []string) {
	read = append(tools(os.Getenv("HOME"), os.Getenv("PATH")), n.bin, n.clones.of(a.Repo, a.Key.Project).Folder)
	return read, []string{place.tmp(), place.cache()}
}

// tools are the folders in the home folder that programs are installed in. A
// program on the PATH is often a link into one of them.
func tools(home, path string) (folders []string) {
	for _, dir := range filepath.SplitList(path) {
		if within(home, dir) {
			folders = append(folders, dir)
		}
	}
	for _, name := range []string{
		".bun", ".nvm", ".volta", ".local/share/mise", ".local/share/fnm", ".local/share/pnpm",
		".local/share/uv/python", ".local/share/uv/tools",
		".pyenv", ".rbenv", ".rustup", ".cargo/bin", "go/bin", "go/pkg/mod/golang.org",
	} {
		dir := filepath.Join(home, name)
		if _, err := os.Stat(dir); err == nil {
			folders = append(folders, dir)
		}
	}
	return folders
}

func within(parent, folder string) bool {
	rel, err := filepath.Rel(parent, folder)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

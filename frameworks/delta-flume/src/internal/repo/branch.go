package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The functions here bring a branch from an agent's checkout to origin, by way
// of the clone. The checkout is not trusted. Git never opens it outside the
// agent's sandbox, because whatever is in its .git decides what git reads and
// runs. The agent packs its commits itself, and only the pack leaves.

// ErrNothingNew: the branch has no commit that the default branch lacks.
var ErrNothingNew = errors.New("the branch has no commits of its own; commit your work first")

var errDetached = errors.New("no branch is checked out; go back to yours first")

// ErrOthers: someone else has pushed to the branch.
var ErrOthers = errors.New("someone else has pushed to this branch")

// ErrGuarded: the branch changes something that takes a human's permission.
var ErrGuarded = errors.New("this vessel instance may not change this")

// MaxPack is the most that a packed branch can hold, in bytes.
const MaxPack = 64 << 20

// Pack returns the commits that the branch of a checkout has and the default
// branch lacks. It runs in the agent's sandbox.
func Pack(ctx context.Context, checkout string) ([]byte, error) {
	branch, err := Git(ctx, checkout, Quick, "symbolic-ref", "HEAD")
	if err != nil {
		return nil, errDetached
	}
	if n, err := Git(ctx, checkout, Quick, "rev-list", "--count", DefaultBranch+"..HEAD"); err != nil {
		return nil, err
	} else if strings.TrimSpace(n) == "0" {
		return nil, ErrNothingNew
	}
	folder, err := os.MkdirTemp("", "flume-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	file := filepath.Join(folder, "bundle")
	if _, err := Git(ctx, checkout, 2*Quick, "bundle", "create", "--quiet", "--version=2", file, strings.TrimSpace(branch), "^"+DefaultBranch); err != nil {
		return nil, err
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxPack {
		return nil, fmt.Errorf("your commits hold %d MB, and at most %d can be handed in; is there a large file that does not belong there?", info.Size()>>20, MaxPack>>20)
	}
	return os.ReadFile(file)
}

// Take brings a branch that Pack has packed into the clone, and returns its
// newest commit. Nothing reaches origin yet, but it refuses what Push would.
func (c *Clone) Take(ctx context.Context, pack []byte, branch string, guarded []string) (commit string, err error) {
	if err := c.Fetch(ctx); err != nil {
		return "", err
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	mine := "refs/flume/taken/" + branch
	if err := c.take(ctx, pack, branch, mine); err != nil {
		return "", err
	}
	if commit, err = c.commit(ctx, mine); err != nil {
		return "", err
	}
	_, err = c.check(ctx, branch, commit, guarded)
	return commit, err
}

// Push brings a commit that Take has returned to its branch on origin. It
// touches no other branch. An agent may rewrite its own commits, but not drop
// someone else's, and it may change nothing in the guarded folders. Origin can
// have changed since Take, so all of this is checked again.
func (c *Clone) Push(ctx context.Context, branch, commit string, guarded []string) error {
	if err := c.Fetch(ctx); err != nil {
		return err
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	there, err := c.check(ctx, branch, commit, guarded)
	if err != nil {
		return err
	}
	// It is noted first, so a push that is cut off is not taken for someone
	// else's afterwards.
	if _, err := c.git(ctx, "update-ref", "refs/flume/sent/"+branch+"/"+commit, commit); err != nil {
		return err
	}
	if there == commit {
		return nil
	}
	_, err = c.git(ctx, "push", "--quiet", "--no-verify", "--force-with-lease="+branch+":"+there,
		"origin", commit+":refs/heads/"+branch)
	return err
}

// check says whether a commit may become the branch on origin, and which one is
// there now, or "" when there is none.
func (c *Clone) check(ctx context.Context, branch, commit string, guarded []string) (there string, err error) {
	if n, err := c.git(ctx, "rev-list", "--count", DefaultBranch+".."+commit); err != nil {
		return "", err
	} else if n == "0" {
		return "", ErrNothingNew
	}
	if len(guarded) > 0 {
		// The two are compared as they are now. What the branch started from
		// says nothing, because the agent can start from any old commit.
		changed, err := c.git(ctx, append([]string{"diff", "--name-only", "--no-renames", DefaultBranch, commit, "--"}, guarded...)...)
		if err != nil {
			return "", err
		}
		if changed != "" {
			first, _, _ := strings.Cut(changed, "\n")
			return "", fmt.Errorf("%w: %s", ErrGuarded, first)
		}
	}
	var (
		// sent has every commit that was pushed from here.
		sent = "refs/flume/sent/" + branch + "/"
		// kept is the newest commit there that did not come from here.
		kept = "refs/flume/kept/" + branch
	)
	there, _ = c.commit(ctx, "refs/remotes/origin/"+branch)
	if there != "" {
		if ours, _ := c.commit(ctx, sent+there); ours == "" {
			if _, err := c.git(ctx, "update-ref", kept, there); err != nil {
				return "", err
			}
		}
	}
	if others, _ := c.commit(ctx, kept); others != "" {
		if _, err := c.git(ctx, "merge-base", "--is-ancestor", others, commit); err != nil {
			return "", fmt.Errorf("%w, and its commit %s is missing in yours. If you have rebased, undo that first; git reflog says where your branch was. Then run: git fetch origin && git merge origin/%s", ErrOthers, others[:10], branch)
		}
	}
	return there, nil
}

// packStart is how a pack begins. Git takes a file that begins in another way
// for a link to a repository, and would follow it.
const packStart = "# v2 git bundle\n"

// take fetches the branch from its pack.
func (c *Clone) take(ctx context.Context, pack []byte, branch, into string) error {
	if !bytes.HasPrefix(pack, []byte(packStart)) {
		return errors.New("that is not what flume pr packs")
	}
	file, err := os.CreateTemp(c.Folder, "taken-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(pack)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	// It checks every object, because they come from the agent.
	if _, err := Git(ctx, c.Folder, Quick, "-c", "fetch.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		file.Name(), "+refs/heads/"+branch+":"+into); err != nil {
		// Nothing else writes to the clone now, so what is half done is this.
		half, _ := filepath.Glob(filepath.Join(c.Folder, "objects", "pack", "tmp_*"))
		for _, name := range half {
			os.Remove(name)
		}
		return fmt.Errorf("take your commits; are they on the branch %s? %w", branch, err)
	}
	return nil
}

func (c *Clone) git(ctx context.Context, args ...string) (string, error) {
	out, err := Git(ctx, c.Folder, 2*Quick, args...)
	return strings.TrimSpace(out), err
}

func (c *Clone) commit(ctx context.Context, ref string) (string, error) {
	return c.git(ctx, "rev-parse", "--quiet", "--verify", ref+"^{commit}")
}

// Default is the name of the default branch, such as main.
func (c *Clone) Default(ctx context.Context) (string, error) {
	ref, err := c.git(ctx, "symbolic-ref", DefaultBranch)
	return strings.TrimPrefix(ref, "refs/remotes/origin/"), err
}

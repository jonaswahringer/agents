package repo

import (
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
	if _, err := Git(ctx, checkout, 2*Quick, "bundle", "create", "--quiet", file, strings.TrimSpace(branch), "^"+DefaultBranch); err != nil {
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

// Hand pushes a branch that Pack has packed to origin. It touches no other
// branch. An agent may rewrite its own commits, but not drop someone else's,
// and it may change nothing in the guarded folders.
func (c *Clone) Hand(ctx context.Context, pack []byte, branch string, guarded []string) error {
	if err := c.Fetch(ctx); err != nil {
		return err
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	var (
		mine   = "refs/flume/taken/" + branch
		pushed = "refs/flume/pushed/" + branch
		theirs = "refs/remotes/origin/" + branch
		// kept is the newest commit there that did not come from here.
		kept = "refs/flume/kept/" + branch
	)
	if err := c.take(ctx, pack, branch, mine); err != nil {
		return err
	}
	commit, err := c.commit(ctx, mine)
	if err != nil {
		return err
	}
	if n, err := c.git(ctx, "rev-list", "--count", DefaultBranch+".."+mine); err != nil {
		return err
	} else if n == "0" {
		return ErrNothingNew
	}
	if len(guarded) > 0 {
		changed, err := c.git(ctx, append([]string{"diff", "--name-only", "--no-renames", DefaultBranch + "..." + mine, "--"}, guarded...)...)
		if err != nil {
			return err
		}
		if changed != "" {
			first, _, _ := strings.Cut(changed, "\n")
			return fmt.Errorf("%w: %s", ErrGuarded, first)
		}
	}
	// A branch that is not there yet, or not pushed from here, has no commit.
	there, _ := c.commit(ctx, theirs)
	if last, _ := c.commit(ctx, pushed); there != "" && there != last {
		if _, err := c.git(ctx, "update-ref", kept, there); err != nil {
			return err
		}
	}
	if others, _ := c.commit(ctx, kept); others != "" {
		if _, err := c.git(ctx, "merge-base", "--is-ancestor", others, mine); err != nil {
			return fmt.Errorf("%w, and its commit %s is missing in yours; run: git fetch origin && git merge origin/%s", ErrOthers, others[:10], branch)
		}
	}
	if there != commit {
		if _, err := c.git(ctx, "push", "--quiet", "--no-verify", "--force-with-lease="+branch+":"+there,
			"origin", mine+":refs/heads/"+branch); err != nil {
			return err
		}
	}
	_, err = c.git(ctx, "update-ref", pushed, commit)
	return err
}

// take fetches the branch from its pack.
func (c *Clone) take(ctx context.Context, pack []byte, branch, into string) error {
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
	if _, err := c.git(ctx, "-c", "fetch.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		file.Name(), "+refs/heads/"+branch+":"+into); err != nil {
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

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
// of the clone. The checkout is not trusted: git only reads commits out of it,
// which it can do safely, and every setting and login comes from the user.

// ErrNothingNew: the branch has no commit that the default branch lacks.
var ErrNothingNew = errors.New("the branch has no commits of its own; commit your work first")

// ErrOthers: someone else has pushed to the branch.
var ErrOthers = errors.New("someone else has pushed to this branch")

// Hand pushes a branch of a checkout to origin, and returns its newest commit.
// It touches no other branch. An agent may rewrite its own commits, but not
// drop someone else's.
func (c *Clone) Hand(ctx context.Context, checkout, branch string) (commit string, err error) {
	if err := c.Fetch(ctx); err != nil {
		return "", err
	}
	c.busy.Lock()
	defer c.busy.Unlock()
	mine, pushed, theirs := "refs/flume/taken/"+branch, "refs/flume/pushed/"+branch, "refs/remotes/origin/"+branch
	if err := plain(checkout); err != nil {
		return "", err
	}
	if _, err := c.git(ctx, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		checkout, "+refs/heads/"+branch+":"+mine); err != nil {
		return "", fmt.Errorf("take the branch: %w", err)
	}
	if commit, err = c.commit(ctx, mine); err != nil {
		return "", err
	}
	if n, err := c.git(ctx, "rev-list", "--count", DefaultBranch+".."+mine); err != nil {
		return "", err
	} else if n == "0" {
		return "", ErrNothingNew
	}
	// A branch that is not there yet, or not pushed from here, has no commit.
	there, _ := c.commit(ctx, theirs)
	last, _ := c.commit(ctx, pushed)
	if there != "" && there != last && there != commit {
		if _, err := c.git(ctx, "merge-base", "--is-ancestor", there, mine); err != nil {
			return "", fmt.Errorf("%w; run: git fetch origin && git merge origin/%s", ErrOthers, branch)
		}
	}
	if there != commit {
		if _, err := c.git(ctx, "push", "--quiet", "--no-verify", "--force-with-lease="+branch+":"+there,
			"origin", mine+":refs/heads/"+branch); err != nil {
			return "", err
		}
	}
	_, err = c.git(ctx, "update-ref", pushed, commit)
	return commit, err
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

// plain refuses a checkout that borrows its commits from another repository.
// An agent could point it at one it cannot read itself.
func plain(checkout string) error {
	for _, part := range []string{".git", ".git/objects", ".git/refs"} {
		if info, err := os.Lstat(filepath.Join(checkout, part)); err != nil {
			return err
		} else if !info.IsDir() {
			return fmt.Errorf("%s in the checkout is not a folder", part)
		}
	}
	for _, part := range []string{".git/objects/info/alternates", ".git/commondir"} {
		if _, err := os.Lstat(filepath.Join(checkout, part)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the checkout has a %s", part)
		}
	}
	return nil
}

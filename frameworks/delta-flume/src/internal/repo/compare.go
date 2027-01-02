package repo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Diff is what a commit changes since it left the default branch. First comes
// how much in which file, and then the lines.
func (c *Clone) Diff(ctx context.Context, commit string) (string, error) {
	return Git(ctx, c.Folder, 2*Quick, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--stat", "--patch", DefaultBranch+"..."+commit)
}

// Differs are the files in an agent's checkout that are not as in a commit of
// the clone, or that the commit does not have. What the project's .gitignore
// names does not count.
//
// The checkout's own git could say anything. So git runs in an empty repository
// that borrows the clone's files, and only looks at the ones in the checkout.
func (c *Clone) Differs(ctx context.Context, checkout, commit string) (files []string, err error) {
	empty, err := os.MkdirTemp("", "delta-flume-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(empty)
	if _, err := Git(ctx, empty, Quick, "init", "--quiet", "--template="); err != nil {
		return nil, err
	}
	own := filepath.Join(empty, ".git")
	if err := os.WriteFile(filepath.Join(own, "objects", "info", "alternates"), []byte(filepath.Join(c.Folder, "objects")+"\n"), 0o600); err != nil {
		return nil, err
	}
	git := func(args ...string) (string, error) {
		in := []string{"-c", "core.excludesFile=" + os.DevNull, "-c", "core.fsmonitor=false", "--git-dir=" + own, "--work-tree=" + checkout}
		return Git(ctx, checkout, Slow, append(in, args...)...) // it reads every file
	}
	if _, err := git("read-tree", commit); err != nil {
		return nil, err
	}
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all"},
		{"ls-files", "-z", "--others", "--exclude-standard", "--directory", "--no-empty-directory"},
	} {
		out, err := git(args...)
		if err != nil {
			return nil, err
		}
		files = append(files, strings.FieldsFunc(out, func(r rune) bool { return r == 0 })...)
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

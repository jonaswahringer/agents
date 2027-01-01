package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Ignored are the folders in a checkout that one of its .gitignore files names,
// and of which git has nothing. One that only holds ignored files, such as the
// folder of a .env, is not among them.
//
// An agent can have worked in the checkout, and the settings in its .git can run
// a command. So git runs in an empty repository instead, and gets only the list
// of the files that the checkout's own git has.
func Ignored(ctx context.Context, checkout string) (folders []string, err error) {
	index := filepath.Join(checkout, ".git", "index")
	if info, err := os.Lstat(index); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file: %w", index, errors.Join(err, os.ErrInvalid))
	}
	text, err := os.ReadFile(index)
	if err != nil {
		return nil, err
	}
	empty, err := os.MkdirTemp("", "delta-flume-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(empty)
	if _, err := Git(ctx, empty, Quick, "init", "--quiet", "--template="); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(empty, ".git", "index"), text, 0o600); err != nil {
		return nil, err
	}
	// Only the project says what is ignored, and not the user's own settings.
	in := []string{"-c", "core.excludesFile=" + os.DevNull, "-c", "core.fsmonitor=false", "--git-dir=" + filepath.Join(empty, ".git"), "--work-tree=" + checkout}
	all, err := Git(ctx, empty, Quick, append(in, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")...)
	if err != nil {
		return nil, err
	}
	var asked strings.Builder
	for path := range strings.SplitSeq(all, "\x00") {
		if strings.HasSuffix(path, "/") {
			asked.WriteString(path + "\x00")
		}
	}
	named, err := git(ctx, empty, Quick, asked.String(), append(in, "check-ignore", "-z", "--stdin")...)
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // none of them
	}
	if err != nil {
		return nil, err
	}
	last := "/"
	for path := range strings.SplitSeq(strings.TrimSuffix(named, "\x00"), "\x00") {
		// They are sorted, so what is in a folder comes after it.
		if !strings.HasPrefix(path, last) {
			folders, last = append(folders, strings.TrimSuffix(path, "/")), path
		}
	}
	return folders, nil
}

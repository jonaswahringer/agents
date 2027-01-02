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
	// Through a link, this could be the list of another checkout.
	for _, folder := range []string{checkout, filepath.Dir(index)} {
		if info, err := os.Lstat(folder); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s is not a folder: %w", folder, errors.Join(err, os.ErrInvalid))
		}
	}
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
			asked.WriteString(strings.TrimSuffix(path, "/") + "\x00" + path + "\x00")
		}
	}
	named, err := git(ctx, empty, Quick, asked.String(), append(in, "check-ignore", "-z", "--verbose", "--stdin")...)
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil // none of them
	}
	if err != nil {
		return nil, err
	}
	last := "/"
	// Git says four things about each: the file and the line of the rule that
	// counts, the rule, and the path.
	for said := strings.Split(named, "\x00"); len(said) > 4; said = said[4:] {
		file, rule, path := said[0], said[2], said[3]
		folder, inside := strings.CutSuffix(path, "/")
		switch {
		case strings.HasPrefix(rule, "!"): // it is not ignored
		case inside && file != path+".gitignore": // only what is in it, by a rule from elsewhere
		case strings.HasPrefix(folder+"/", last): // they are sorted, so what is in a folder comes after it
		default:
			folders, last = append(folders, folder), folder+"/"
		}
	}
	return folders, nil
}

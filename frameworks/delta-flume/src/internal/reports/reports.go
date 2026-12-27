// Package reports publishes reports with a command of the user's, so any
// report store works that has one.
package reports

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Command publishes a file. The file's path is added as its last argument, and
// the first address it prints is where the report is.
type Command []string

var address = regexp.MustCompile(`https?://[^\s"'<>]+`)

// Publish publishes the file at a path and returns its address.
func (c Command) Publish(ctx context.Context, path string) (url string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, c[0], append(c[1:len(c):len(c)], path)...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return "", fmt.Errorf("publish the report: %w", err)
	}
	if url = address.FindString(string(out)); url == "" {
		return "", fmt.Errorf("publish the report: %s printed no address", c[0])
	}
	return url, nil
}

package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

// version is set when a release is built. See release.sh.
var version = fromSource

// fromSource is the version of a program that is not from a release.
const fromSource = "built from source"

func showVersion(_ context.Context, c call) error {
	if done, err := c.parse(c.flags("delta-flume version shows which version this is.\n")); done {
		return err
	}
	fmt.Fprintf(c.stdout, "delta-flume %s\n", version)
	return nil
}

// compareVersions says whether this computer or the server has to be updated.
func compareVersions(ctx context.Context, server *client.Client) (line string, err error) {
	theirs, err := server.Version(ctx)
	if notOurs := (*client.NotOurs)(nil); errors.As(err, &notOurs) {
		// It has let this computer in, so it is a server from before it could
		// tell its version.
		return "!!  version the server is older than this computer; " + updateThere, nil
	}
	if err != nil {
		return "", err
	}
	if version == fromSource || theirs == fromSource {
		return "", nil // there is nothing to compare
	}
	switch order := compare(version, theirs); {
	case order < 0:
		return fmt.Sprintf("!!  version this computer has %s, the server %s; run: delta-flume update", version, theirs), nil
	case order > 0:
		return fmt.Sprintf("!!  version this computer has %s, the server only %s; %s", version, theirs, updateThere), nil
	}
	return "ok  version " + version, nil
}

const updateThere = "on its computer, run delta-flume update and restart it"

// compare orders two versions such as 0.1.9 and 0.1.10.
func compare(a, b string) int {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(left), len(right)) {
		x, _ := strconv.Atoi(left[i])
		y, _ := strconv.Atoi(right[i])
		if x != y {
			return x - y
		}
	}
	return len(left) - len(right)
}

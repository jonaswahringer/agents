package main

import (
	"context"
	"fmt"
)

// version is set when a release is built. See release.sh.
var version = "built from source"

func showVersion(_ context.Context, c call) error {
	if done, err := c.parse(c.flags("delta-flume version shows which version this is.\n")); done {
		return err
	}
	fmt.Fprintf(c.stdout, "delta-flume %s\n", version)
	return nil
}

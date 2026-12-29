package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

const checkUsage = `delta-flume check tests the connection of this computer: whether the server
answers, whether it lets this computer in, and whether both have the same version. A computer that runs agents has a
second connection, for its node, and that is tested as well.
`

func check(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags(checkUsage)); done {
		return err
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	commands, err := commandsConnection()
	node, nodeErr := readConnection(home.nodeConnection())
	switch {
	case errors.Is(nodeErr, errNotConnected):
		nodeErr = nil // most computers run no node
	case errors.Is(err, errNotConnected):
		err = nil // and one can run nothing else
	}
	if err == nil && commands != (connection{}) {
		err = try(ctx, c, "access", commands, true)
	}
	if nodeErr == nil && node != (connection{}) {
		// Once is enough to compare the versions with the same server.
		nodeErr = try(ctx, c, "node", node, node.Server != commands.Server)
	}
	if err != nil && nodeErr != nil && err.Error() == nodeErr.Error() {
		return err // it is the same server, so once is enough
	}
	return errors.Join(err, nodeErr)
}

// try uses a connection once, and prints what works. what is its line's name.
func try(ctx context.Context, c call, what string, to connection, versions bool) error {
	server, err := client.New(to.Server, to.Token)
	if err != nil {
		return err
	}
	start := time.Now()
	me, err := server.Me(ctx)
	unknown := (*client.Unknown)(nil)
	if err == nil || errors.As(err, &unknown) {
		fmt.Fprintf(c.stdout, "ok  %-7s %s answers in %d ms\n", "server", to.Server, time.Since(start).Milliseconds())
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "ok  %-7s %s, %s\n", what, me.Name, me.Kind.May())
	if !versions {
		return nil
	}
	line, err := compareVersions(ctx, server)
	if line != "" {
		fmt.Fprintln(c.stdout, line)
	}
	return err
}

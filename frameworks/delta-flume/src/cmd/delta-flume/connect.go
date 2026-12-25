package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

const connectUsage = `delta-flume connect lets this machine's commands use a server.

  --server  the server's address, such as http://100.64.0.1:7420

It reads the token from its input, so that it does not end up in your shell's
history. Make one on a machine that is connected: delta-flume token create
`

func connect(ctx context.Context, c call) error {
	flags := c.flags(connectUsage)
	address := flags.String("server", "", "")
	if done, err := c.parse(flags, "server"); done {
		return err
	}
	fmt.Fprint(c.stderr, "Token: ")
	line, err := bufio.NewReader(c.stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	to := connection{Server: *address, Token: strings.TrimSpace(line)}
	if to.Token == "" {
		return errors.New("no token was given")
	}
	server, err := client.New(to.Server, to.Token)
	if err != nil {
		return err
	}
	// Ask before saving, so a connection that is saved has worked once.
	me, err := server.Me(ctx)
	if err != nil {
		return err
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	if err := home.writeConnection(to); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "connected to %s as %s (%s)\n", to.Server, me.Name, me.Kind)
	return nil
}

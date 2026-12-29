package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
)

const connectUsage = `delta-flume connect lets this computer use a server. It shows a link and a code,
and you allow the computer in your inbox, such as on your phone.

  --server      the server's address, such as https://mini.example.ts.net:7420.
                It has to be the one that the server was started with.
  --name        what to call this computer (default its own name)
  --with-token  use a token instead, such as a node's. It is read from the input,
                so that it does not end up in your shell's history. Make one on a
                computer that is connected: delta-flume token create

A machine can have both: a connection for its commands, and one for its node.
`

func connect(ctx context.Context, c call) error {
	flags := c.flags(connectUsage)
	address := flags.String("server", "", "")
	name := flags.String("name", machineName(), "")
	withToken := flags.Bool("with-token", false, "")
	if done, err := c.parse(flags, "server"); done {
		return err
	}
	home, err := findHome()
	if err != nil {
		return err
	}
	to := connection{Server: strings.TrimRight(*address, "/")}
	var me access.Token
	if *withToken {
		to.Token, me, err = askToken(ctx, c, to.Server)
	} else {
		have, _ := readConnection(home.connectionFile()) // one that is broken gets replaced
		if have.Server == to.Server {
			if done, err := stillWorks(ctx, c, have); done {
				return err
			}
		}
		to.Token, me, err = askToJoin(ctx, c, to.Server, *name)
	}
	if err != nil {
		return err
	}
	file := home.connectionFile()
	if me.Kind == access.Node {
		file = home.nodeConnection()
	}
	if err := writeConnection(file, to); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "connected to %s as %s (%s)\n", to.Server, me.Name, me.Kind)
	fmt.Fprintln(c.stderr, "Test it at any time with: delta-flume check")
	return nil
}

// stillWorks tries a connection this computer has. When the server no longer
// knows it, done is false, and the computer has to ask again.
func stillWorks(ctx context.Context, c call, have connection) (done bool, err error) {
	server, err := client.New(have.Server, have.Token)
	if err != nil {
		return true, err
	}
	me, err := server.Me(ctx)
	if unknown := (*client.Unknown)(nil); errors.As(err, &unknown) {
		return false, nil
	}
	if err == nil {
		fmt.Fprintf(c.stdout, "already connected to %s as %s (%s)\n", have.Server, me.Name, me.Kind)
	}
	return true, err
}

// askToken reads a token's secret, and asks the server whose it is. So a
// connection that is saved has worked once.
func askToken(ctx context.Context, c call, address string) (secret string, me access.Token, err error) {
	fmt.Fprint(c.stderr, "Token: ")
	line, err := readLine(ctx, c.stdin)
	if err != nil {
		return "", me, err
	}
	secret = strings.TrimSpace(line)
	if secret == "" {
		return "", me, errors.New("no token was given")
	}
	server, err := client.New(address, secret)
	if err != nil {
		return "", me, err
	}
	me, err = server.Me(ctx)
	return secret, me, err
}

var (
	// askEvery is how often a computer looks whether it was let in.
	askEvery = 2 * time.Second
	// askFor is a little longer than the server keeps a request open.
	askFor = 11 * time.Minute
)

// askToJoin makes a secret, and waits until the user has let it in.
func askToJoin(ctx context.Context, c call, address, name string) (secret string, me access.Token, err error) {
	secret = access.NewSecret(access.Device)
	server, err := client.New(address, secret)
	if err != nil {
		return "", me, err
	}
	asked, err := server.AskToJoin(ctx, name)
	if err != nil {
		return "", me, err
	}
	fmt.Fprintf(c.stderr, "Open this in a browser that has your inbox, such as on your phone:\n\n  %s\n\n", asked.Link)
	fmt.Fprint(c.stderr, forPhone(asked.Link, isTerminal(c.stderr)), "\n")
	fmt.Fprintf(c.stderr, "Allow %s only if you see the same code there: %s\n\nWaiting for you to allow it ...\n", name, asked.Code)

	ctx, cancel := context.WithTimeoutCause(ctx, askFor, errors.New("not connected: the server no longer answers"))
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return "", me, context.Cause(ctx)
		case <-time.After(askEvery):
		}
		is, err := server.Joined(ctx)
		if err != nil {
			continue // the network can come back
		}
		switch is.State {
		case join.Allowed:
			// From here on the token works, so nothing may keep it from being saved.
			return secret, access.Token{Name: is.Name, Kind: access.Device}, nil
		case join.Refused:
			return "", me, errors.New("not connected: you refused this computer")
		case join.Ended:
			return "", me, errors.New("not connected: nobody allowed it within ten minutes; run this again")
		}
	}
}

// readLine reads one line, and stops waiting for it when ctx ends.
func readLine(ctx context.Context, from io.Reader) (string, error) {
	type result struct {
		line string
		err  error
	}
	read := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(from).ReadString('\n')
		read <- result{line, err}
	}()
	select {
	case got := <-read:
		if errors.Is(got.err, io.EOF) { // the last line may have no end
			got.err = nil
		}
		return got.line, got.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

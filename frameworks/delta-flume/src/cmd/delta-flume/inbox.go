package main

import (
	"context"
	"fmt"
)

const inboxUsage = `delta-flume inbox prints a link that connects a browser to your inbox. It works
once, and for ten minutes. A browser stays connected.

  --name  the device the browser is on, such as ipad (default this one)
`

func openInbox(ctx context.Context, c call) error {
	flags := c.flags(inboxUsage)
	name := flags.String("name", "", "")
	if done, err := c.parse(flags); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	link, err := server.Invite(ctx, *name)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, link)
	return nil
}

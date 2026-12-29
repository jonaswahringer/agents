package main

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

const tokenCreateUsage = `delta-flume token create makes a token and prints it once. Both flags are required.

  --name  who will use it, such as macbook
  --kind  device  one of your own machines: it can do everything
          script  a scan or CI job: it can only hand in work
          node    a machine that runs agents

Give it to the other machine with: delta-flume connect --with-token
One of your own computers needs none: delta-flume connect asks for you.
`

func tokenCreate(ctx context.Context, c call) error {
	flags := c.flags(tokenCreateUsage)
	name := flags.String("name", "", "")
	var kind access.Kind
	flags.Func("kind", "", func(s string) (err error) {
		kind, err = access.ParseKind(s)
		return err
	})
	if done, err := c.parse(flags, "name", "kind"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	secret, err := server.AddToken(ctx, *name, kind)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, secret)
	return nil
}

func tokenList(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags("delta-flume token list shows the tokens, without their secrets.\n")); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	all, err := server.Tokens(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	for _, t := range all {
		fmt.Fprintf(table, "%s\t%s\tsince %s\n", t.Name, t.Kind, t.CreatedAt.Local().Format(time.DateOnly))
	}
	return table.Flush()
}

const tokenRemoveUsage = `delta-flume token remove makes a token stop working at once.

  --name  the token's name, as delta-flume token list shows it
`

func tokenRemove(ctx context.Context, c call) error {
	flags := c.flags(tokenRemoveUsage)
	name := flags.String("name", "", "")
	if done, err := c.parse(flags, "name"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	if err := server.RemoveToken(ctx, *name); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "removed %s\n", *name)
	return nil
}

package main

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/jonaswahringer/delta-flume/src/internal/project"
)

const projectAddUsage = `delta-flume project add lets the server work in a project. Both flags are required.

  --name  how keys refer to the project, such as tiro
  --repo  where to clone it from; the server needs access to it

  delta-flume project add --name tiro --repo git@github.com:me/tiro.git

The server makes its own clone, and never touches the ones you work in.
`

func projectAdd(ctx context.Context, c call) error {
	flags := c.flags(projectAddUsage)
	var p project.Project
	flags.StringVar(&p.Name, "name", "", "")
	flags.StringVar(&p.Repo, "repo", "", "")
	if done, err := c.parse(flags, "name", "repo"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	if err := server.AddProject(ctx, p); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "added %s\n", p.Name)
	return nil
}

func projectList(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags("delta-flume project list shows the projects the server works in.\n")); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	all, err := server.Projects(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	for _, p := range all {
		fmt.Fprintf(table, "%s\t%s\n", p.Name, p.Repo)
	}
	return table.Flush()
}

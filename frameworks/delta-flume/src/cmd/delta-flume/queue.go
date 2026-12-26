package main

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

const queueUsage = `flume queue shows the work that is not finished, and what it waits for.

  --all  the finished work as well
`

func queue(ctx context.Context, c call) error {
	flags := c.flags(queueUsage)
	all := flags.Bool("all", false, "")
	if done, err := c.parse(flags); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	units, err := server.Units(ctx, *all)
	if err != nil {
		return err
	}
	if len(units) == 0 {
		fmt.Fprintln(c.stdout, "nothing to do")
		return nil
	}
	table := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	for _, u := range units {
		note := u.Waits
		if note == "" {
			note = u.Detail
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", u.Status, u.Priority, firstLine(u.Key.String()), ago(time.Since(u.UpdatedAt)), firstLine(note))
	}
	return table.Flush()
}

// firstLine is what fits in a table, and safe to print: some of the text is
// from an agent, and a terminal obeys control characters.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, line)
	if short := []rune(line); len(short) > 300 {
		return string(short[:299]) + "…"
	}
	return line
}

// ago is a rough length of time, such as 5m, 3h or 12d.
func ago(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

const retryUsage = `flume retry queues failed work again. Its agent goes on where it stopped.

  --key   <vessel>/<project>/<instance>/<subject>
  --note  something the agent should know this time (optional)
`

func retry(ctx context.Context, c call) error {
	flags := c.flags(retryUsage)
	var key unit.Key
	flags.TextVar(&key, "key", key, "")
	note := flags.String("note", "", "")
	if done, err := c.parse(flags, "key"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	if err := server.Retry(ctx, api.Retried{Key: key, Note: *note}); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "queued %s\n", key)
	return nil
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

const submitUsage = `flume submit hands in one unit. All four flags are required.

  --key           <vessel>/<project>/<instance>/<subject>
  --message       what the agent should do; the same message again is dropped
  --priority      what waiting costs: low, normal, high or critical
  --trigger-name  what found the work; "manual" for a one-off

  flume submit --key maintenance/tiro/dependencies/lodash \
    --message "lodash 4.17.20 → 4.17.21" --priority low --trigger-name weekly-scan

It prints what became of the unit: queued, updated or dropped.
`

func submit(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("submit", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(stderr, submitUsage) }
	var in api.Submission
	flags.Func("key", "", func(s string) error { return in.Key.UnmarshalText([]byte(s)) })
	flags.StringVar(&in.Message, "message", "", "")
	flags.Func("priority", "", func(s string) error { return in.Priority.UnmarshalText([]byte(s)) })
	flags.StringVar(&in.TriggerName, "trigger-name", "", "")
	if done, err := parse(flags, args, stderr); done {
		return err
	}
	var missing []string
	if in.Key == (unit.Key{}) {
		missing = append(missing, "--key")
	}
	if in.Message == "" {
		missing = append(missing, "--message")
	}
	if in.Priority == 0 {
		missing = append(missing, "--priority")
	}
	if in.TriggerName == "" {
		missing = append(missing, "--trigger-name")
	}
	if len(missing) > 0 {
		fmt.Fprintf(stderr, "flume submit: %s missing\n\n%s", strings.Join(missing, ", "), submitUsage)
		return errUsage
	}

	home, err := findHome()
	if err != nil {
		return err
	}
	receipt, err := client.New(home.socket()).Submit(ctx, in)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s %s\n", receipt.Result, in.Key)
	return nil
}

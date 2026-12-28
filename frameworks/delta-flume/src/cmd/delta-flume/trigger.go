package main

import (
	"context"
	"fmt"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
)

const triggerUsage = `delta trigger hands in one piece of work. All four flags are required.

  --key           <vessel>/<project>/<instance>/<subject>
  --message       what the agent should do; the same message again is dropped
  --priority      what waiting costs: low, normal, high or critical
  --trigger-name  what found the work; "manual" for a one-off

  delta trigger --key maintenance/tiro/dependencies/lodash \
    --message "lodash 4.17.20 → 4.17.21" --priority low --trigger-name weekly-scan

It prints what became of it: queued, updated or dropped.
`

func trigger(ctx context.Context, c call) error {
	flags := c.flags(triggerUsage)
	var in api.Trigger
	flags.TextVar(&in.Key, "key", in.Key, "")
	flags.StringVar(&in.Message, "message", "", "")
	flags.TextVar(&in.Priority, "priority", in.Priority, "")
	flags.StringVar(&in.TriggerName, "trigger-name", "", "")
	if done, err := c.parse(flags, "key", "message", "priority", "trigger-name"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	receipt, err := server.Trigger(ctx, in)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "%s %s\n", receipt.Result, in.Key)
	return nil
}

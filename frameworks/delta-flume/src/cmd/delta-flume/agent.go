package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

// The commands here are the ones an agent uses. They talk to the node that
// started it.

const doneUsage = `flume done says that you are finished with your unit, and ends your work.

Commit first. What is not committed is not handed in.
`

func done(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags(doneUsage)); done {
		return err
	}
	node, err := client.NewAgent()
	if err != nil {
		return err
	}
	if err := node.Done(ctx); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "done; stop here")
	return nil
}

const askUsage = `flume ask asks a human something, and ends your work until they answer.

  --question  everything they need to know to answer, in a few plain sentences
`

func ask(ctx context.Context, c call) error {
	flags := c.flags(askUsage)
	question := flags.String("question", "", "")
	if done, err := c.parse(flags, "question"); done {
		return err
	}
	if strings.TrimSpace(*question) == "" {
		return errors.New("the question is empty")
	}
	node, err := client.NewAgent()
	if err != nil {
		return err
	}
	if err := node.Ask(ctx, *question); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "asked; stop here, and you go on with the answer")
	return nil
}

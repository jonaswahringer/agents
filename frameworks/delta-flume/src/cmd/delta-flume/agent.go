package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// The commands here are the ones an agent uses. They talk to the node that
// started it.

const prUsage = `flume pr pushes your branch and opens its pull request, or updates the open one.

  --title      what changes, in one line
  --body-file  a file with the description in Markdown; - reads it from the input
`

func pr(ctx context.Context, c call) error {
	flags := c.flags(prUsage)
	title, file := flags.String("title", "", ""), flags.String("body-file", "", "")
	if done, err := c.parse(flags, "title", "body-file"); done {
		return err
	}
	body, err := c.read(*file)
	if err != nil {
		return err
	}
	node, err := client.NewAgent()
	if err != nil {
		return err
	}
	pack, err := repo.Pack(ctx, ".")
	if err != nil {
		return err
	}
	url, err := node.PR(ctx, api.Change{Title: *title, Body: body, Pack: pack})
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, url)
	return nil
}

const reportUsage = `flume report hands in a report. The same file name again is a new version of it.

  --file  one HTML file that needs no other file
`

func report(ctx context.Context, c call) error {
	flags := c.flags(reportUsage)
	file := flags.String("file", "", "")
	if done, err := c.parse(flags, "file"); done {
		return err
	}
	text, err := c.read(*file)
	if err != nil {
		return err
	}
	node, err := client.NewAgent()
	if err != nil {
		return err
	}
	url, err := node.Report(ctx, api.Document{Name: filepath.Base(*file), Text: text})
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, url)
	return nil
}

// read returns what is in a file, or in the input when its name is -.
func (c call) read(file string) (string, error) {
	if file == "-" {
		text, err := io.ReadAll(c.stdin)
		return string(text), err
	}
	text, err := os.ReadFile(file)
	return string(text), err
}

const doneUsage = `flume done says that you are finished with your unit, and ends your work.

Hand in what you have first, with flume pr or flume report. If there was nothing
to do, there is nothing to hand in.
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

// Command mac-image makes the image that macOS sandboxes are copies of.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
)

func main() {
	from := flag.String("from", "ghcr.io/cirruslabs/macos-tahoe-base:latest", "a macOS image with Tart's guest agent")
	name := flag.String("name", "agent-mac", "the image's name")
	claude := flag.String("claude", "", "Claude Code for macOS, one file")
	script := flag.String("script", "image/mac.sh", "what prepares the machine")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := prepare(ctx, *from, *name, *claude, *script); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func prepare(ctx context.Context, from, name, claude, script string) (err error) {
	t := box.Tools["tart"]
	if err := box.Create(ctx, t, name, box.Spec{Image: from, CPUs: 4, MemoryMB: 8192}); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			t.Remove(context.WithoutCancel(ctx), name)
		}
	}()
	program, err := os.Open(claude)
	if err != nil {
		return err
	}
	defer program.Close()
	steps, err := os.ReadFile(script)
	if err != nil {
		return err
	}
	for _, step := range []struct {
		in   io.Reader
		line string
	}{{program, "cat > /tmp/claude"}, {strings.NewReader(string(steps)), "zsh -l -s"}} {
		out, code, err := box.Run(ctx, t, name, nil, step.in, "sh", "-c", step.line)
		fmt.Print(out)
		if err != nil || code != 0 {
			return fmt.Errorf("%s: %w (%d)", step.line, err, code)
		}
	}
	return t.Stop(ctx, name)
}

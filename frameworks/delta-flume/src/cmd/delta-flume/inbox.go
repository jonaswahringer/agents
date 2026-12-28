package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"rsc.io/qr"

	"github.com/jonaswahringer/delta-flume/src/internal/network"
)

const inboxUsage = `delta-flume inbox prints a link that connects a browser to your inbox, and a code
to scan with a phone. It works once, and for ten minutes. A browser stays
connected, and shows how to get messages on its device.

  --name  the device the browser is on, such as iphone (default this one)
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
	fmt.Fprint(c.stderr, forPhone(link, isTerminal(c.stderr)))
	fmt.Fprintln(c.stdout, link)
	return nil
}

// forPhone is what a person sees next to the link. A script gets only the link.
func forPhone(link string, terminal bool) string {
	if u, err := url.Parse(link); err == nil && network.Loopback(u.Hostname()) {
		return "Only this machine can open this. For another device, start the server with --listen or --url.\n"
	}
	code, err := qr.Encode(link, qr.L)
	if err != nil || !terminal {
		return ""
	}
	return picture(code)
}

func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// picture draws a code for a terminal. A character is one point wide and two
// high: the upper one is the character, and the lower one is behind it. So a
// terminal with space between its lines leaves no gaps in the code.
func picture(code *qr.Code) string {
	const edge = 2
	// These are exact, because a terminal's own black and white can be any color.
	color := func(x, y int) string {
		if code.Black(x, y) {
			return "2;0;0;0"
		}
		return "2;255;255;255"
	}
	var b strings.Builder
	for y := -edge; y < code.Size+edge; y += 2 {
		for x := -edge; x < code.Size+edge; x++ {
			fmt.Fprintf(&b, "\x1b[38;%s;48;%sm▀", color(x, y), color(x, y+1))
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String()
}

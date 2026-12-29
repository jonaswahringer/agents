// Command delta-flume runs agent work: delta routes it, and flume does it.
//
// It is one program with three names. Called as delta or flume it runs only
// the commands of that half, and as delta-flume or dfl it runs all of them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jonaswahringer/delta-flume/src/internal/claude"
)

// command is one thing the program can do.
type command struct {
	// of is the name the command belongs to: delta, flume or delta-flume.
	of string
	// name is one or two words, such as "project add".
	name string
	// about is for the help. A command without it is not for people.
	about string
	run   func(ctx context.Context, c call) error
}

// call is one use of a command.
type call struct {
	command
	args           []string
	stdin          io.Reader
	stdout, stderr io.Writer
}

// commands are in the order the help shows them.
var commands = []command{
	{"delta", "trigger", "hand in one piece of work", trigger},
	{"flume", "queue", "show the work and what it waits for", queue},
	{"flume", "retry", "try failed work again", retry},
	{"flume", "pr", "for agents: hand in a change as a pull request", pr},
	{"flume", "report", "for agents: hand in a report", report},
	{"flume", "vessels", "for triage agents: show where work can go", showVessels},
	{"flume", "propose", "for triage agents: propose where work should go", propose},
	{"flume", "done", "for agents: say that you are finished", done},
	{"flume", "ask", "for agents: ask a human something, and stop", ask},
	{whole, "inbox", "open the inbox in a browser: what waits for you", openInbox},
	{whole, "serve", "run the server", serve},
	{whole, "node", "run agents on this machine", runNode},
	{whole, claude.WebCheck, "", checkWeb},
	{whole, "connect", "let this computer use a server", connect},
	{whole, "check", "test the connection to the server", check},
	{whole, "project add", "let the server work in a project", projectAdd},
	{whole, "project list", "show the projects", projectList},
	{whole, "token create", "make a token for another machine or a script", tokenCreate},
	{whole, "token list", "show the tokens", tokenList},
	{whole, "token remove", "make a token stop working", tokenRemove},
	{whole, "push list", "show the devices that get messages", pushList},
	{whole, "push remove", "make a device get no more messages", pushRemove},
	{whole, "push test", "send a message to one or all of them", pushTest},
	{whole, "update", "get the newest version of this program", update},
	{whole, "version", "show which version this is", showVersion},
}

const (
	whole = "delta-flume"
	alias = "dfl"
)

// errUsage is an error whose explanation has been printed already.
var errUsage = errors.New("wrong usage")

// errSaid is an error that was printed already.
var errSaid = errors.New("it did not work")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop) // a second Ctrl-C ends the program at once
	name := filepath.Base(os.Args[0])
	err := run(ctx, name, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	switch {
	case errors.Is(err, errUsage):
		os.Exit(2)
	case errors.Is(err, errSaid):
		os.Exit(1)
	case err != nil:
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
}

// run finds the command and runs it. as is the name the program was called by.
func run(ctx context.Context, as string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	half := as == "delta" || as == "flume"
	if len(args) == 0 {
		fmt.Fprint(stderr, help(as, half))
		return errUsage
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, help(as, half))
		return nil
	}
	for _, c := range commands {
		words := strings.Fields(c.name)
		if len(args) < len(words) || strings.Join(args[:len(words)], " ") != c.name {
			continue
		}
		if half && c.of != as {
			fmt.Fprintf(stderr, "%s: that command is %q\n", as, c.of+" "+c.name)
			return errUsage
		}
		return c.run(ctx, call{c, args[len(words):], stdin, stdout, stderr})
	}
	fmt.Fprintf(stderr, "%s: there is no command %q\n\n%s", as, strings.Join(args[:min(2, len(args))], " "), help(as, half))
	return errUsage
}

// help lists the commands that the program has under a name.
func help(as string, half bool) string {
	var text strings.Builder
	text.WriteString("delta routes the work, flume does it.\n\n")
	for _, c := range commands {
		if c.about != "" && (!half || c.of == as) {
			fmt.Fprintf(&text, "  %-26s %s\n", c.of+" "+c.name, c.about)
		}
	}
	fmt.Fprintf(&text, "\nAdd -h to a command to see its flags. %s is short for each of the names.\n", alias)
	return text.String()
}

// flags starts a command's flags. usage is what -h and a mistake print.
func (c call) flags(usage string) *flag.FlagSet {
	flags := flag.NewFlagSet(c.of+" "+c.name, flag.ContinueOnError)
	flags.SetOutput(c.stderr)
	flags.Usage = func() { fmt.Fprint(c.stderr, usage) }
	return flags
}

// parse reads a command's flags. It takes no other arguments, so that every
// value has a name. When done is true, the command has nothing left to do.
func (c call) parse(flags *flag.FlagSet, required ...string) (done bool, err error) {
	switch err := flags.Parse(c.args); {
	case errors.Is(err, flag.ErrHelp):
		return true, nil
	case err != nil:
		return true, errUsage
	case flags.NArg() > 0:
		fmt.Fprintf(c.stderr, "%s: %q has no flag in front of it\n", flags.Name(), flags.Arg(0))
		return true, errUsage
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	var missing []string
	for _, name := range required {
		if !given[name] {
			missing = append(missing, "--"+name)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(c.stderr, "%s: %s missing\n\n", flags.Name(), strings.Join(missing, ", "))
		flags.Usage()
		return true, errUsage
	}
	return false, nil
}

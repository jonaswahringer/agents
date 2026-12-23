// Command flume queues units of work for vessels. "flume serve" runs the
// server, and every other command calls it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

const usage = `flume queues units of work for vessels.

  flume serve    run the server
  flume submit   hand in one unit

"flume <command> -h" explains a command's flags.
`

// errUsage is an error whose explanation has been printed already.
var errUsage = errors.New("wrong usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	switch {
	case errors.Is(err, errUsage):
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "flume:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errUsage
	}
	switch args[0] {
	case "serve":
		return serve(ctx, args[1:], stderr)
	case "submit":
		return submit(ctx, args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	}
	fmt.Fprintf(stderr, "flume: there is no command %q\n\n%s", args[0], usage)
	return errUsage
}

// parse reads a command's flags. It takes no other arguments, so that every
// value has a name. When done is true, the command has nothing left to do.
func parse(flags *flag.FlagSet, args []string, stderr io.Writer) (done bool, err error) {
	flags.SetOutput(stderr)
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return true, nil
	case err != nil:
		return true, errUsage
	case flags.NArg() > 0:
		fmt.Fprintf(stderr, "flume %s: %q has no flag in front of it\n", flags.Name(), flags.Arg(0))
		return true, errUsage
	}
	return false, nil
}

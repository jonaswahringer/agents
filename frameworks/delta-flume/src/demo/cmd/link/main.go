// Command link runs in a sandbox. It is the inner end of the pipe to the node.
package main

import (
	"fmt"
	"os"

	"github.com/jonaswahringer/delta-flume/src/demo/door"
)

func main() {
	err := door.Link("127.0.0.1:3128", door.Pipe{Reader: os.Stdin, WriteCloser: os.Stdout}, func() { fmt.Fprintln(os.Stderr, "link: ready") })
	if err != nil {
		fmt.Fprintln(os.Stderr, "link:", err)
		os.Exit(1)
	}
}

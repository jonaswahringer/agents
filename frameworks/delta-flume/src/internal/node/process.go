package node

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// grace is how long a program gets to end by itself when it is stopped.
var grace = 10 * time.Second

const maxOutput = 256 << 20

// process is a program that works in a unit's folder. What it prints goes to
// the end of the unit's log.
type process struct {
	cmd *exec.Cmd
	log *os.File
	// from is where its output begins in the log.
	from int64
}

// start starts a program in the unit's folder. It keeps the lock on the folder
// for as long as it runs, even when the node is gone.
func (p place) start(cmd *exec.Cmd, held *os.File) (*process, error) {
	log, err := os.OpenFile(p.log(), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	from, err := log.Seek(0, io.SeekEnd)
	if err == nil {
		cmd.Stdout, cmd.Stderr = log, log
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it has no terminal, even when the node has one
		cmd.ExtraFiles = []*os.File{held}
		err = cmd.Start()
	}
	if err != nil {
		log.Close()
		return nil, err
	}
	return &process{cmd, log, from}, nil
}

// wait returns what the program printed, once it has ended. It stops the
// program when ctx ends, and everything that the program has left running.
func (p *process) wait(ctx context.Context) (output []byte, err error) {
	defer p.log.Close()
	ended := make(chan error, 1)
	go func() { ended <- p.cmd.Wait() }()
	select {
	case err = <-ended:
	case <-ctx.Done():
		syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(grace):
		}
		err = context.Cause(ctx)
	}
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	output, readErr := io.ReadAll(io.NewSectionReader(p.log, p.from, maxOutput))
	return output, errors.Join(err, readErr)
}

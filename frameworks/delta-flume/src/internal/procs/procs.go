// Package procs ends the processes that something has left behind in a folder.
package procs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// process is what the system knows of one of this user's processes.
type process struct {
	pid int
	// uses are the folder it is in and the files it reads and prints to.
	uses []string
}

// ErrLeft: something in the folder does not end.
var ErrLeft = errors.New("a process in the folder does not end")

// Clear ends every process of this user that is in the folder, or reads or
// prints to a file there. It finds those that have left their group, too. A
// process in a terminal stays, because a person is using it.
//
// It is for what is left by accident. A process that wants to stay can leave the
// folder and close its files; it is still in its sandbox then.
func Clear(folder string) error {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	// Each round can find what a process of the round before has started.
	for range 100 {
		all, err := list()
		if err != nil {
			return err
		}
		found := false
		for _, p := range all {
			if p.pid != os.Getpid() && p.isIn(folder) && !inTerminal(p.pid) {
				found = true
				syscall.Kill(p.pid, syscall.SIGKILL)
			}
		}
		if !found {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ErrLeft
}

func (p process) isIn(folder string) bool {
	for _, path := range p.uses {
		if path == folder || strings.HasPrefix(path, folder+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

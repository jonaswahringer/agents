package procs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// lsof usually answers in a fraction of a second. When the machine stalls it can
// take far longer, and then the next try often works at once.
var (
	lsof     = "/usr/sbin/lsof"
	patience = 10 * time.Second
)

const tries = 3

func list() (all []process, err error) {
	var out []byte
	for range tries {
		if out, err = askLsof(); err == nil {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("list the running processes: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, err := strconv.Atoi(line[1:])
			if err != nil {
				return nil, fmt.Errorf("list the running processes: %w", err)
			}
			all = append(all, process{pid: pid})
		case 'n':
			last := &all[len(all)-1]
			last.uses = append(last.uses, line[1:])
		}
	}
	return all, nil
}

// askLsof returns what lsof prints about this user's processes.
func askLsof() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, lsof, "-w", "-n", "-P", "-a", "-u", strconv.Itoa(os.Getuid()), "-d", "cwd,0,1,2", "-F", "pn")
	cmd.WaitDelay = time.Second // lsof can have a child that keeps the output open
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("lsof took longer than %s", patience) // what it printed so far is not all
	}
	// It also exits with 1 when it could not look at something, so otherwise
	// only an empty answer is a failure: this process is always there.
	if len(out) == 0 {
		return nil, fmt.Errorf("lsof printed nothing: %w", err)
	}
	return out, nil
}

func inTerminal(pid int) bool {
	out, err := exec.Command("/bin/ps", "-o", "tty=", "-p", strconv.Itoa(pid)).Output()
	tty := strings.TrimSpace(string(out))
	return err == nil && tty != "" && tty != "??"
}

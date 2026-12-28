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

func list() (all []process, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// It also exits with 1 when it could not look at something, so only an
	// empty answer is a failure: this process is always there.
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-w", "-n", "-P", "-a", "-u", strconv.Itoa(os.Getuid()), "-d", "cwd,0,1,2", "-F", "pn").Output()
	if len(out) == 0 {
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

func inTerminal(pid int) bool {
	out, err := exec.Command("/bin/ps", "-o", "tty=", "-p", strconv.Itoa(pid)).Output()
	tty := strings.TrimSpace(string(out))
	return err == nil && tty != "" && tty != "??"
}

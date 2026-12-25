package procs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func list() (all []process, err error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("list the running processes: %w", err)
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		p := process{pid: pid}
		// The links of other users' processes cannot be read.
		for _, link := range []string{"cwd", "fd/0", "fd/1", "fd/2"} {
			if path, err := os.Readlink(filepath.Join("/proc", entry.Name(), link)); err == nil {
				p.uses = append(p.uses, path)
			}
		}
		all = append(all, p)
	}
	return all, nil
}

func inTerminal(pid int) bool {
	text, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// The name can have spaces and brackets in it. After it come the state,
	// the parent, the group, the session and the terminal.
	fields := strings.Fields(string(text[bytes.LastIndexByte(text, ')')+1:]))
	return len(fields) > 4 && fields[4] != "0"
}

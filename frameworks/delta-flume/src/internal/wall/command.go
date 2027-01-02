package wall

import (
	"os/exec"
)

// Command runs a shell script in a folder, behind the wall and without a
// network. Nothing that it starts can leave either. It needs Writable and Open
// to be complete, because it gets nothing else of what is Closed.
func (w Wall) Command(folder, script string, env []string) (*exec.Cmd, error) {
	args, err := w.sandbox(folder)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(args[0], append(args[1:], "/bin/sh", "-c", script)...)
	cmd.Dir, cmd.Env = folder, env
	return cmd, nil
}

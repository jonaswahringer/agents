// Package claude runs Claude Code as an agent, inside its own sandbox.
package claude

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/node"
)

// Runner starts Claude Code with the login it has on this machine.
type Runner struct {
	// Program is the path of claude.
	Program string
	// Model is the model to use, or "" for the default.
	Model string
}

// oldest is the first version that the wall was tried with. An older one could
// ignore a setting it does not know, and then its tools could read every file.
var oldest = []int{2, 1, 355}

// Find looks for claude on the PATH.
func Find(ctx context.Context) (Runner, error) {
	program, err := exec.LookPath("claude")
	if err != nil {
		return Runner{}, errors.New("Claude Code is not installed on this machine, or claude is not on the PATH")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, program, "--version").Output()
	if err != nil {
		return Runner{}, fmt.Errorf("ask Claude Code for its version: %w", err)
	}
	var version [3]int
	if _, err := fmt.Sscanf(string(out), "%d.%d.%d", &version[0], &version[1], &version[2]); err != nil {
		return Runner{}, fmt.Errorf("Claude Code names a version that this program cannot read: %q", out)
	}
	if slices.Compare(version[:], oldest) < 0 {
		return Runner{}, fmt.Errorf("Claude Code is version %d.%d.%d here, and agents need %d.%d.%d or newer; run: claude update", version[0], version[1], version[2], oldest[0], oldest[1], oldest[2])
	}
	return Runner{Program: program}, nil
}

// Command is node.Runner's.
func (r Runner) Command(job node.Job) (*exec.Cmd, error) {
	settings := filepath.Join(job.Folder, "claude.json")
	text, err := json.MarshalIndent(settingsFor(job), "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(settings, text, 0o600); err != nil {
		return nil, err
	}
	session, known, err := sessionOf(job)
	if err != nil {
		return nil, err
	}
	args := []string{
		"--print", "--output-format", "stream-json", "--verbose",
		"--settings", settings,
		// Nothing from the project or the user counts besides these settings.
		// Both can name programs that run outside the sandbox, and an agent
		// can change the project's.
		"--setting-sources", "", "--strict-mcp-config",
		"--tools", strings.Join(tools, ","),
		"--append-system-prompt", refused,
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	prompt := job.Task
	if known {
		args, prompt = append(args, "--resume", session), job.Update
	} else {
		args = append(args, "--session-id", session)
	}
	cmd := exec.Command(r.Program, args...)
	cmd.Dir = job.Repo
	// Claude Code gives its shell a temporary folder that all its sessions
	// share. It reads this file before every command, which puts that right. The
	// second line is for zsh, which keeps the text of a <<EOF in /tmp otherwise.
	shell := filepath.Join(job.Folder, "shell")
	if err := os.WriteFile(shell, fmt.Appendf(nil, "export TMPDIR='%s'\nexport TMPPREFIX='%[1]s/zsh'\n", job.Temp), 0o600); err != nil {
		return nil, err
	}
	cmd.Env = append(job.Env, "CLAUDE_CODE_TMPDIR="+job.Temp, "CLAUDE_ENV_FILE="+shell)
	cmd.Stdin = strings.NewReader(prompt)
	return cmd, nil
}

// refused is for an agent that would take one refused command as a sign that it
// may run nothing at all, and give up. Claude Code asks about some commands
// only because of how they are written, even in a sandbox.
const refused = `Nobody is there to approve a shell command. When one is refused, that is about how this one is written, such as a cd together with a variable in front of a program. It says nothing about other commands. Split it into simple ones, one call each, and go on.`

var tools = []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep", "Task", "TodoWrite"}

// registries are where packages come from. They are the only places outside
// this machine that a command of the agent can reach. Go's is missing, because
// the node passes that one on.
var registries = []string{
	"registry.npmjs.org", "registry.yarnpkg.com",
	"pypi.org", "files.pythonhosted.org",
	"index.crates.io", "static.crates.io",
	"rubygems.org", "index.rubygems.org",
}

// settingsFor is the wall around the agent. Claude Code's own tools stay in the
// checkout, and its shell runs in a sandbox of the operating system. If that
// sandbox is missing, Claude Code does not start.
func settingsFor(job node.Job) any {
	type object = map[string]any
	return object{
		"includeCoAuthoredBy": false, // the commits are the user's
		"permissions": object{
			"defaultMode":                          "dontAsk",
			"allow":                                tools,
			"deny":                                 []string{"Edit(/.git/**)", "Edit(/.claude/**)"},
			"blockReadsOutsideWorkingDirectories":  true,
			"blockWritesOutsideWorkingDirectories": true,
		},
		"sandbox": object{
			"enabled":                  true,
			"failIfUnavailable":        true,
			"allowUnsandboxedCommands": false,
			"autoAllowBashIfSandboxed": true,
			"network":                  object{"allowedDomains": slices.Concat(job.Reach, registries)},
			"filesystem": object{
				"denyRead":   private(job.Private),
				"allowRead":  slices.Concat([]string{job.Repo}, job.MayRead, job.MayWrite, certificates()),
				"allowWrite": job.MayWrite,
			},
		},
	}
}

// private are the folders on this machine that can hold something of a
// person's: every home folder, what other programs put aside for a moment, the
// data and settings of services such as a database, and other disks.
//
// They are the real ones and not links to them. When the link /tmp is closed,
// Claude Code's shell cannot write the file in which it notes the folder it is
// in, and then every command that went well looks like one that failed.
func private(more []string) (folders []string) {
	home, _ := os.UserHomeDir()
	for _, folder := range append([]string{
		home, "/Users", "/home", "/root", "/tmp", "/var/tmp", "/var/folders", "/Volumes", "/mnt", "/media", "/srv",
		"/opt/homebrew/var", "/opt/homebrew/etc", "/usr/local/var", "/usr/local/etc", "/var/lib", "/var/log", "/var/backups",
	}, more...) {
		real, err := filepath.EvalSymlinks(folder)
		if err == nil && !slices.Contains(folders, real) {
			folders = append(folders, real)
		}
	}
	return folders
}

// certificates are what programs need of the closed folders to check whom they
// are talking to.
func certificates() (paths []string) {
	for _, pattern := range []string{"openssl*", "ca-certificates"} {
		for _, etc := range []string{"/opt/homebrew/etc", "/usr/local/etc"} {
			found, _ := filepath.Glob(filepath.Join(etc, pattern))
			paths = append(paths, found...)
		}
	}
	return paths
}

// sessionOf is the unit's session, and whether Claude Code has it already.
func sessionOf(job node.Job) (id string, known bool, err error) {
	file := filepath.Join(job.Folder, "session")
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		b := make([]byte, 16)
		rand.Read(b)
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80 // a random UUID
		id = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
		return id, false, os.WriteFile(file, []byte(id), 0o600)
	}
	if err != nil {
		return "", false, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	found, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", string(text)+".jsonl"))
	return string(text), len(found) > 0, err
}

// Problem is node.Runner's. Claude Code ends its output with a line that says
// how it went. Without one, it has printed what went wrong as plain text.
func (Runner) Problem(output []byte) string {
	lines := bufio.NewScanner(bytes.NewReader(output))
	lines.Buffer(nil, len(output)+1)
	var plain string
	for lines.Scan() {
		var line struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
			IsError bool   `json:"is_error"`
			Result  string `json:"result"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			// A line of JSON that was cut off tells a person nothing.
			if text := strings.TrimSpace(lines.Text()); text != "" && text[0] != '{' {
				plain = text
			}
			continue
		}
		if line.Type == "result" {
			if !line.IsError {
				return ""
			}
			if line.Result == "" {
				return line.Subtype
			}
			return line.Result
		}
	}
	return plain
}

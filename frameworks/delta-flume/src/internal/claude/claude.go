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
	// OnlyReads takes the tools away that could change something, such as for
	// an agent that reviews.
	OnlyReads bool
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
	cmd, err := r.Open(job)
	if err != nil {
		return nil, err
	}
	session, err := SessionOf(job)
	if err != nil {
		return nil, err
	}
	known, err := session.Known()
	if err != nil {
		return nil, err
	}
	prompt := job.Task
	if known {
		cmd.Args, prompt = append(cmd.Args, "--resume", session.ID), job.Update
	} else {
		cmd.Args = append(cmd.Args, "--session-id", session.ID)
	}
	cmd.Stdin = strings.NewReader(prompt)
	return cmd, nil
}

// Open is the command without a session and a prompt, for a caller that leads
// the agent through several of them.
func (r Runner) Open(job node.Job) (*exec.Cmd, error) {
	settings := filepath.Join(job.Folder, "claude.json")
	check, err := webCheck()
	if err != nil {
		return nil, err
	}
	text, err := json.MarshalIndent(r.settingsFor(job, check), "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(settings, text, 0o600); err != nil {
		return nil, err
	}
	args := []string{
		"--print", "--output-format", "stream-json", "--verbose",
		"--settings", settings,
		// Nothing from the project or the user counts besides these settings.
		// Both can name programs that run outside the sandbox, and an agent
		// can change the project's.
		"--setting-sources", "", "--strict-mcp-config",
		"--tools", strings.Join(r.toolsFor(job), ","),
	}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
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
	cmd.Env = append(job.Env, "CLAUDE_CODE_TMPDIR="+job.Temp, "CLAUDE_ENV_FILE="+shell,
		// An agent that waits for a command in the background prints nothing,
		// and would look like one that hangs. In front, one takes 10 minutes at
		// most.
		"CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1", "BASH_MAX_TIMEOUT_MS=600000",
	)
	return cmd, nil
}

func (r Runner) toolsFor(job node.Job) []string {
	if r.OnlyReads {
		return []string{"Read", "Glob", "Grep"}
	}
	tools := []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep", "Task", "TodoWrite"}
	if job.ReadsWeb {
		tools = append(tools, "WebSearch", "WebFetch")
	}
	return tools
}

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
// checkout and the unit's temporary folder, and its shell runs in a sandbox of the operating system. If that
// sandbox is missing, Claude Code does not start.
func (r Runner) settingsFor(job node.Job, webCheck string) any {
	type object = map[string]any
	type list = []any
	wall := WallFor(job)
	return object{
		"includeCoAuthoredBy": false, // the commits are the user's
		"permissions": object{
			// What is not allowed below would need a person's yes. Nobody is
			// there, so it is refused, unless the hook below says yes.
			"defaultMode": "default",
			"allow":       r.toolsFor(job),
			"deny":        []string{"Edit(/.git/**)", "Edit(/.claude/**)"},
			// Where it writes a report before it hands it in.
			"additionalDirectories":                []string{job.Temp},
			"blockReadsOutsideWorkingDirectories":  true,
			"blockWritesOutsideWorkingDirectories": true,
		},
		"hooks": object{
			"PreToolUse": list{object{
				"matcher": "WebFetch", "hooks": list{object{"type": "command", "command": webCheck}},
			}},
			// Claude Code wants a yes for some shell commands only because of
			// how they are written, such as one with a path outside the checkout
			// and an equals sign. An agent took that for a ban on all commands,
			// and gave up. The sandbox is what holds a command back, however it
			// is written.
			"PermissionRequest": list{object{
				"matcher": "^Bash$", "hooks": list{object{"type": "command", "command": "echo '" + yes + "'"}},
			}},
		},
		"sandbox": object{
			"enabled":                  true,
			"failIfUnavailable":        true,
			"allowUnsandboxedCommands": false,
			"autoAllowBashIfSandboxed": true,
			"network":                  object{"allowedDomains": wall.Domains},
			"filesystem": object{
				"denyRead":   wall.DenyRead,
				"allowRead":  wall.AllowRead,
				"allowWrite": wall.AllowWrite, // and the checkout, without being told
				"denyWrite":  wall.DenyWrite,
			},
		},
	}
}

// Wall is what holds a command of the agent back. In each pair of folders, the
// exception wins: AllowRead over DenyRead, and DenyWrite over AllowWrite.
type Wall struct {
	// Domains are all that a command can reach.
	Domains             []string
	DenyRead, AllowRead []string
	// AllowWrite leaves out the checkout.
	AllowWrite, DenyWrite []string
}

// WallFor is the wall around the commands of a job.
func WallFor(job node.Job) Wall {
	return Wall{
		Domains:    slices.Concat(job.Reach, registries),
		DenyRead:   private(job.Private),
		AllowRead:  slices.Concat([]string{job.Repo}, job.MayRead, job.MayWrite, certificates()),
		AllowWrite: job.MayWrite,
		DenyWrite:  shared(),
	}
}

// yes is how a hook answers when Claude Code asks for permission.
const yes = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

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

// shared are the temporary folders that all Claude Code sessions of this user
// have in common. Claude Code opens them for writing by itself. A file that an
// agent leaves there could be run by a session that has no sandbox.
func shared() []string {
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		tmp = "/tmp"
	}
	return []string{filepath.Join(tmp, "claude"), filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))}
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

// Session is a unit's conversation with Claude Code.
type Session struct {
	ID string
	// Transcript is a pattern that finds the file Claude Code keeps it in. There
	// is none before the session has begun.
	Transcript string
}

// SessionOf is the unit's session. It stays the same from run to run.
func SessionOf(job node.Job) (s Session, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return s, err
	}
	file := filepath.Join(job.Folder, "session")
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		b := make([]byte, 16)
		rand.Read(b)
		b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80 // a random UUID
		text = fmt.Appendf(nil, "%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
		err = os.WriteFile(file, text, 0o600)
	}
	return Session{string(text), filepath.Join(home, ".claude", "projects", "*", string(text)+".jsonl")}, err
}

// Known says whether Claude Code has the session already.
func (s Session) Known() (bool, error) {
	found, err := filepath.Glob(s.Transcript)
	return len(found) > 0, err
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

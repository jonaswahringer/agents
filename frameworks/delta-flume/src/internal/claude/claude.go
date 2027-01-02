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
	"github.com/jonaswahringer/delta-flume/src/internal/wall"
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

// Write is node.Runner's.
func (r Runner) Write(job node.Job) (*exec.Cmd, error) {
	session, known, err := sessionOf(job)
	if err != nil {
		return nil, err
	}
	cmd, err := r.open(job, toolsFor(job))
	if err != nil {
		return nil, err
	}
	if known {
		cmd.Args = append(cmd.Args, "--resume", session)
		cmd.Stdin = strings.NewReader(job.Update)
	} else {
		cmd.Args = append(cmd.Args, "--session-id", session)
		cmd.Stdin = strings.NewReader(job.Task)
	}
	return cmd, nil
}

// Review is node.Runner's.
func (r Runner) Review(job node.Job) (*exec.Cmd, error) {
	tools := []string{"Read", "Glob", "Grep"}
	if job.ReadsWeb {
		tools = append(tools, web...)
	}
	cmd, err := r.open(job, tools)
	if err != nil {
		return nil, err
	}
	cmd.Args = append(cmd.Args, "--no-session-persistence", "--json-schema", verdict)
	cmd.Stdin = strings.NewReader(job.Task)
	return cmd, nil
}

// verdict is the form of a node.Verdict.
const verdict = `{"type":"object","properties":{` +
	`"problems":{"type":"array","items":{"type":"string"},"description":"what has to change before anyone else sees the work, one entry each, with the place and the reason"},` +
	`"remarks":{"type":"array","items":{"type":"string"},"description":"what is only worth knowing, one short sentence each"}},` +
	`"required":["problems","remarks"],"additionalProperties":false}`

// Verdict is node.Runner's.
func (Runner) Verdict(output []byte) (v node.Verdict, err error) {
	said, plain := result(output)
	switch {
	case said == nil && plain != "":
		return v, errors.New(plain)
	case said == nil:
		return v, errors.New("it ended without a verdict")
	case said.IsError:
		return v, errors.New(said.problem())
	}
	var form struct{ Problems, Remarks *[]string }
	if err := json.Unmarshal(said.Structured, &form); err != nil || form.Problems == nil || form.Remarks == nil {
		return v, errors.New("its verdict does not have the form it was asked for")
	}
	return node.Verdict{Problems: *form.Problems, Remarks: *form.Remarks}, nil
}

// Check is node.Runner's.
func (Runner) Check(job node.Job, command string) (*exec.Cmd, error) {
	return wallFor(job, job.Repo).Command(job.Repo, command, job.Env)
}

// wallFor is the wall around the commands of a job. Claude Code opens the
// checkout for writing by itself, and others need it among the writable folders.
func wallFor(job node.Job, writable ...string) wall.Wall {
	return wall.Around(append([]string{job.Repo}, job.MayRead...), append(writable, job.MayWrite...), job.Private)
}

// open is Claude Code inside its wall, with only these tools. It still needs a
// session and a prompt.
func (r Runner) open(job node.Job, tools []string) (*exec.Cmd, error) {
	settings := filepath.Join(job.Folder, "claude.json")
	check, err := webCheck()
	if err != nil {
		return nil, err
	}
	text, err := json.MarshalIndent(settingsFor(job, tools, check), "", "  ")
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
		"--tools", strings.Join(tools, ","),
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

func toolsFor(job node.Job) []string {
	tools := []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep", "Task", "TodoWrite"}
	if job.ReadsWeb {
		tools = append(tools, web...)
	}
	return tools
}

var web = []string{"WebSearch", "WebFetch"}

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
func settingsFor(job node.Job, tools []string, webCheck string) any {
	type object = map[string]any
	type list = []any
	files := wallFor(job)
	return object{
		"includeCoAuthoredBy": false, // the commits are the user's
		"permissions": object{
			// What is not allowed below would need a person's yes. Nobody is
			// there, so it is refused, unless the hook below says yes.
			"defaultMode": "default",
			"allow":       tools,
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
			"network":                  object{"allowedDomains": slices.Concat(job.Reach, registries)},
			"filesystem": object{
				"denyRead":   files.Closed,
				"allowRead":  files.Open,
				"allowWrite": files.Writable, // and the checkout, without being told
				"denyWrite":  shared(),
			},
		},
	}
}

// yes is how a hook answers when Claude Code asks for permission.
const yes = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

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

// Problem is node.Runner's.
func (Runner) Problem(output []byte) string {
	said, plain := result(output)
	switch {
	case said == nil:
		return plain
	case said.IsError:
		return said.problem()
	}
	return ""
}

// line is one that Claude Code prints. The last says how it went.
type line struct {
	Type       string          `json:"type"`
	Subtype    string          `json:"subtype"`
	IsError    bool            `json:"is_error"`
	Result     string          `json:"result"`
	Structured json.RawMessage `json:"structured_output"`
}

func (l line) problem() string {
	if l.Result == "" {
		return l.Subtype
	}
	return l.Result
}

// result finds the line that says how it went. Without one, Claude Code has
// printed what went wrong as plain text.
func result(output []byte) (said *line, plain string) {
	lines := bufio.NewScanner(bytes.NewReader(output))
	lines.Buffer(nil, len(output)+1)
	for lines.Scan() {
		var one line
		if json.Unmarshal(lines.Bytes(), &one) != nil {
			// A line of JSON that was cut off tells a person nothing.
			if text := strings.TrimSpace(lines.Text()); text != "" && text[0] != '{' {
				plain = text
			}
			continue
		}
		if one.Type == "result" {
			return &one, ""
		}
	}
	return nil, plain
}

// Package effect is an experiment: a runner that leads Claude Code through
// write, verify and review as separate steps. A program in TypeScript, in steps,
// decides what comes next, and Effect Workflow saves the result of each step.
// The README next to this file compares it with the Claude runner.
package effect

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/claude"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
)

// Runner starts the steps program, which starts the agents.
type Runner struct {
	// Claude runs the agents. It also works alone on a unit whose vessel hands
	// in no pull request, because these steps are about a change.
	Claude claude.Runner
	// Node is the path of Node.js.
	Node string
	// Steps is the folder of the steps program, with its packages installed.
	Steps string
	// Check is the project's own check, for a shell. The steps run it after
	// each change.
	Check string
}

// oldest is the first version of Node.js that runs TypeScript and has all that
// Effect needs.
var oldest = []int{22, 19, 0}

// Find looks for Node.js on the PATH, and for the program in the folder steps.
func Find(ctx context.Context, agents claude.Runner, steps, check string) (Runner, error) {
	if strings.TrimSpace(check) == "" {
		return Runner{}, errors.New("the steps need a check to run after each change, such as: npm test")
	}
	program, err := exec.LookPath("node")
	if err != nil {
		return Runner{}, errors.New("the steps need Node.js, and node is not on the PATH")
	}
	out, err := exec.CommandContext(ctx, program, "--version").Output()
	if err != nil {
		return Runner{}, fmt.Errorf("ask Node.js for its version: %w", err)
	}
	var version [3]int
	if _, err := fmt.Sscanf(string(out), "v%d.%d.%d", &version[0], &version[1], &version[2]); err != nil || slices.Compare(version[:], oldest) < 0 {
		return Runner{}, fmt.Errorf("the steps need Node.js %d.%d.%d or newer, and this is %q", oldest[0], oldest[1], oldest[2], strings.TrimSpace(string(out)))
	}
	if steps, err = filepath.Abs(steps); err != nil {
		return Runner{}, err
	}
	r := Runner{Claude: agents, Node: program, Steps: steps, Check: check}
	for _, file := range []string{r.main(), r.srt()} {
		if _, err := os.Stat(file); err != nil {
			return Runner{}, fmt.Errorf("the steps program is not complete; run npm ci in its folder: %w", err)
		}
	}
	return r, nil
}

func (r Runner) main() string { return filepath.Join(r.Steps, "main.ts") }

// srt is Claude Code's sandbox as a program of its own.
func (r Runner) srt() string {
	return filepath.Join(r.Steps, "node_modules", "@anthropic-ai", "sandbox-runtime", "dist", "cli.js")
}

// plan is what the steps program reads. See steps/plan.ts.
type plan struct {
	Run      string            `json:"run"`
	Database string            `json:"database"`
	Repo     string            `json:"repo"`
	Task     string            `json:"task"`
	Update   string            `json:"update"`
	Writer   agent             `json:"writer"`
	Session  session           `json:"session"`
	Reviewer agent             `json:"reviewer"`
	Sandbox  []string          `json:"sandbox"`
	Env      map[string]string `json:"env"`
	Pass     map[string]string `json:"pass"`
	Check    string            `json:"check"`
}

type agent struct {
	Command []string          `json:"command"`
	Env     map[string]string `json:"env"`
}

type session struct {
	ID         string `json:"id"`
	Transcript string `json:"transcript"`
}

// Command is node.Runner's. The program runs outside the sandbox, because an
// agent that reaches the saved results could write there that its checks have
// passed. All that the agent wrote runs inside.
func (r Runner) Command(job node.Job) (*exec.Cmd, error) {
	if !slices.Contains(job.Outputs, output.PullRequest) {
		return r.Claude.Command(job)
	}
	env, pass := withoutPass(job.Env)
	job.Env = env
	writer, err := r.agent(r.Claude, job)
	if err != nil {
		return nil, err
	}
	// The reviewer has settings of its own, next to the writer's.
	review, reader := job, r.Claude
	review.Folder, reader.OnlyReads = filepath.Join(job.Folder, "reviewer"), true
	if err := os.MkdirAll(review.Folder, 0o700); err != nil {
		return nil, err
	}
	reviewer, err := r.agent(reader, review)
	if err != nil {
		return nil, err
	}
	talk, err := claude.SessionOf(job)
	if err != nil {
		return nil, err
	}
	sandbox, err := r.sandbox(job)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(plan{
		Run: job.Run, Database: filepath.Join(job.Folder, "steps.db"), Repo: job.Repo, Task: job.Task, Update: job.Update,
		Writer: writer, Session: session(talk), Reviewer: reviewer,
		Sandbox: sandbox, Env: variables(env), Pass: variables(pass), Check: r.Check,
	})
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(r.Node, "--disable-warning=ExperimentalWarning", r.main())
	// Not in the checkout: Node.js reads files of the folder it starts in.
	cmd.Dir, cmd.Env, cmd.Stdin = job.Folder, env, bytes.NewReader(text)
	return cmd, nil
}

func (r Runner) agent(c claude.Runner, job node.Job) (agent, error) {
	cmd, err := c.Open(job)
	if err != nil {
		return agent{}, err
	}
	return agent{cmd.Args, variables(cmd.Env)}, nil
}

// withoutPass takes out what lets a command speak for the unit. Without it, an
// agent can neither hand in nor end the run before the steps say so.
func withoutPass(all []string) (env, pass []string) {
	for _, one := range all {
		if strings.HasPrefix(one, "DELTA_FLUME_") {
			pass = append(pass, one)
		} else {
			env = append(env, one)
		}
	}
	return env, pass
}

// sandbox is what goes in front of a command to hold it back as Claude Code
// holds back the agent's own commands.
func (r Runner) sandbox(job node.Job) ([]string, error) {
	type object = map[string]any
	wall := claude.WallFor(job)
	text, err := json.MarshalIndent(object{
		"network": object{"allowedDomains": wall.Domains, "deniedDomains": []string{}},
		"filesystem": object{
			"denyRead": wall.DenyRead, "allowRead": wall.AllowRead,
			"allowWrite": append([]string{job.Repo}, wall.AllowWrite...), "denyWrite": wall.DenyWrite,
		},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	settings := filepath.Join(job.Folder, "sandbox.json")
	if err := os.WriteFile(settings, text, 0o600); err != nil {
		return nil, err
	}
	// The sandbox sets a folder for temporary files that others use as well.
	return []string{r.Node, r.srt(), "--settings", settings, "env", "TMPDIR=" + job.Temp, "TMPPREFIX=" + job.Temp + "/zsh"}, nil
}

func variables(env []string) map[string]string {
	all := make(map[string]string, len(env))
	for _, one := range env {
		name, value, _ := strings.Cut(one, "=")
		all[name] = value
	}
	return all
}

// Problem is node.Runner's. The steps program says at the end what was wrong.
// Without that, the output can be from Claude Code alone.
func (r Runner) Problem(output []byte) string {
	lines := bufio.NewScanner(bytes.NewReader(output))
	lines.Buffer(nil, len(output)+1)
	var problem string
	for lines.Scan() {
		var line struct{ Type, Problem string }
		if json.Unmarshal(lines.Bytes(), &line) == nil && line.Type == "problem" {
			problem = line.Problem
		}
	}
	if problem != "" {
		return problem
	}
	return r.Claude.Problem(output)
}

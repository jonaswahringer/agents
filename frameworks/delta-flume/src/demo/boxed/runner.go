// Package boxed runs Claude Code in a sandbox as an agent of a delta-flume
// node. It fits behind the interface that the node has for all agents: each run is
// a program of its own, which wakes the unit's sandbox, opens its door, and puts
// it back to sleep.
package boxed

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/claude"
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// Runner is a node.Runner.
type Runner struct {
	// Self is this program, started with these arguments and then the path of
	// a job. It must call Work.
	Self []string
	// Tool is the name of the sandbox tool.
	Tool string
	Spec box.Spec
	// Login is what the door puts in the place of the placeholder, and Model
	// where requests for the model go. For tests; empty for Claude's own.
	Login, Model string
	// Permissions is the folder with the permission sets of this node.
	Permissions string
}

// job is what Work needs to know. The login is not in it, because it goes to
// a file.
type job struct {
	node.Job
	Tool        string
	Spec        box.Spec
	Model       string
	Permissions string
}

const login = "BOXED_LOGIN"

// Command is node.Runner's.
func (r Runner) Command(j node.Job) (*exec.Cmd, error) {
	text, err := json.Marshal(job{j, r.Tool, r.Spec, r.Model, r.Permissions})
	if err != nil {
		return nil, err
	}
	file := filepath.Join(j.Folder, "box.json")
	if err := os.WriteFile(file, text, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command(r.Self[0], append(slices.Clone(r.Self[1:]), file)...)
	cmd.Dir, cmd.Env = j.Folder, append(os.Environ(), login+"="+r.Login)
	return cmd, nil
}

// Problem is node.Runner's: the output is Claude Code's.
func (Runner) Problem(output []byte) string { return claude.Runner{}.Problem(output) }

// NameFor is the sandbox of a unit's folder. It begins with the node's part, so
// nodes on one machine know their own.
func NameFor(folder string) string {
	return prefix(filepath.Dir(folder)) + short(filepath.Base(folder), 12)
}

// prefix is what the sandboxes of a node begin with. runs has its units'
// folders.
func prefix(runs string) string {
	if real, err := filepath.EvalSymlinks(runs); err == nil {
		runs = real
	}
	return "flume-" + short(filepath.Clean(runs), 8) + "-"
}

func short(text string, n int) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:n] }

// The node kills a run 10 seconds after it has told it to stop. Until then the
// agent has to end and its sandbox has to sleep.
const (
	toAsk   = time.Second
	toEnd   = 2 * time.Second
	toSleep = 6 * time.Second
)

// Work does one run. It ends when the agent does, or with SIGTERM.
func Work(ctx context.Context, file string) error {
	// The node's lock on the unit's folder comes with the run, as the file
	// after the first three. What a tool leaves running must not hold it.
	syscall.CloseOnExec(3)
	secret := os.Getenv(login)
	os.Unsetenv(login) // no program that starts here needs it
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var j job
	if err := json.Unmarshal(text, &j); err != nil {
		return err
	}
	tool := box.Tools[j.Tool]
	if tool == nil {
		return fmt.Errorf("there is no sandbox tool %q", j.Tool)
	}
	project, err := j.project()
	if err != nil {
		return err
	}
	may, err := permission.For(ctx, repo.New("", project.clone), j.Permissions, project.sums(ctx))
	if err != nil {
		return err
	}
	j.Task, j.Update = j.Task+may.About, j.Update+may.About
	way, pass, err := j.way(may.Rules, secret)
	if err != nil {
		return err
	}
	way.Programs = may.Commands
	log, err := os.OpenFile(filepath.Join(j.Folder, "door.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	way.Log = log
	s, err := open(ctx, tool, NameFor(j.Folder), j.Spec, way, func() error {
		if err := os.Remove(j.conversation()); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), toSleep)
		defer cancel()
		if err := s.Sleep(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "the sandbox does not sleep:", err)
		}
	}()
	if err := project.bring(ctx, s, j.Folder); err != nil {
		return err
	}
	return j.claude(ctx, s, pass)
}

// open wakes the unit's sandbox, or makes it. One that is still awake is from
// a run that was cut off, and starts afresh, so nothing of that run goes on.
func open(ctx context.Context, t box.Tool, name string, spec box.Spec, way session.Way, forget func() error) (*session.Session, error) {
	all, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(all, name) {
		if err := forget(); err != nil { // a conversation went with the sandbox that had it
			return nil, err
		}
		return session.Open(ctx, t, name, spec, way)
	}
	t.Stop(ctx, name) // it fails when the sandbox sleeps already
	return session.Wake(ctx, t, name, way)
}

// way lets the agent reach the node, the model, and what rules has.
func (j job) way(rules []door.Rule, secret string) (way session.Way, pass string, err error) {
	var address string
	for _, pair := range j.Env {
		name, value, _ := strings.Cut(pair, "=")
		switch name {
		case "DELTA_FLUME_AGENT":
			address = value
		case "DELTA_FLUME_PASS":
			pass = value
		}
	}
	to, err := url.Parse(address)
	if err != nil {
		return way, "", err
	}
	var model *url.URL
	if j.Model != "" {
		if model, err = url.Parse(j.Model); err != nil {
			return way, "", err
		}
	}
	return session.Way{Rules: append(slices.Clone(rules), door.Claude(secret, rand.Text(), model)), Node: commands(to)}, pass, nil
}

// commands hands on what the agent's flume commands ask of the node, where the
// run's pass decides. The node also has a relay for packages at this address,
// without a pass and with wider rules than the door's.
func commands(node *url.URL) http.Handler {
	hand := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) { p.SetURL(node) }}
	mux := http.NewServeMux()
	for _, one := range []string{"POST " + api.AgentDone, "POST " + api.AgentAsk, "POST " + api.AgentPR, "POST " + api.AgentReport, "GET " + api.AgentVessels, "POST " + api.AgentPropose} {
		mux.Handle(one, hand)
	}
	return mux
}

// project is what a sandbox gets: the node's own clone of it, and the unit's
// branch. The unit's checkout stays unused. An agent without a sandbox may have
// worked there before, and git would run what such an agent has set up.
type project struct{ clone, branch string }

func (j job) project() (p project, err error) {
	// The node names the clone only among the folders that an agent may read.
	// For real use the job should have it, and the branch, by name.
	i := slices.IndexFunc(j.MayRead, func(folder string) bool {
		return strings.HasSuffix(folder, ".git") && filepath.Base(filepath.Dir(folder)) == "clones"
	})
	if i < 0 {
		return p, errors.New("the job names no clone of the project")
	}
	// The node names the folder after the branch, whose parts have no _.
	branch := "vessel/" + strings.ReplaceAll(filepath.Base(j.Folder), "_", "/")
	if !plain.MatchString(branch) {
		return p, fmt.Errorf("the folder %q has no name of a branch", j.Folder)
	}
	return project{j.MayRead[i], branch}, nil
}

var plain = regexp.MustCompile(`^vessel/[A-Za-z0-9._/-]+$`)

func (p project) git(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "git", append([]string{"-C", p.clone}, args...)...)
}

// sums are the Go modules that the project has on origin's main branch.
func (p project) sums(ctx context.Context) []byte {
	out, _ := p.git(ctx, "grep", "--no-line-number", "--no-column", "--no-color", "-h", "-e", " h1:", repo.DefaultBranch, "--", ":(glob)**/go.sum").Output()
	return out // none is fine: most projects are not in Go
}

// bring puts the project into the sandbox, and later what is new on origin. The
// node has just brought its clone up to date.
func (p project) bring(ctx context.Context, s *session.Session, folder string) error {
	main, err := p.git(ctx, "symbolic-ref", repo.DefaultBranch).Output()
	if err != nil {
		return err
	}
	pack := filepath.Join(folder, "project.bundle")
	defer os.Remove(pack)
	if out, err := p.git(ctx, "bundle", "create", "--quiet", pack, "--remotes=origin").CombinedOutput(); err != nil {
		return fmt.Errorf("pack the project: %w: %s", err, out)
	}
	content, err := os.Open(pack)
	if err != nil {
		return err
	}
	defer content.Close()
	if err := s.Put(ctx, "/work/origin", content); err != nil {
		return err
	}
	// The branch is on origin when it was handed in before, maybe from another
	// machine or from a sandbox that is gone.
	out, code, err := s.Sh(ctx, fmt.Sprintf(`set -e
		if [ ! -d /work/repo ]; then
			rm -rf /work/half && git init -q /work/half && cd /work/half
			git config remote.origin.url /work/origin && git config remote.origin.fetch '+refs/remotes/origin/*:refs/remotes/origin/*'
			git config --add remote.origin.fetch '^refs/remotes/origin/HEAD'
			git fetch -q origin && git symbolic-ref refs/remotes/origin/HEAD %[2]q
			start=refs/remotes/origin/%[1]s && git rev-parse -q --verify "$start" >/dev/null || start=%[2]q
			git checkout -q --no-track -b %[1]q "$start" && mkdir -p /work/tmp && mv /work/half /work/repo
		fi`, p.branch, strings.TrimSpace(string(main))))
	if err != nil || code != 0 {
		return fmt.Errorf("unpack the project: %w (%d): %s", err, code, out)
	}
	return nil
}

// conversation is the file with the id of the one that Claude Code has begun.
func (j job) conversation() string { return filepath.Join(j.Folder, "session") }

// claude starts Claude Code, or lets it go on.
func (j job) claude(ctx context.Context, s *session.Session, pass string) error {
	file := j.conversation()
	id, err := os.ReadFile(file)
	prompt, how := j.Update, "--resume"
	if errors.Is(err, os.ErrNotExist) {
		id, prompt, how = []byte(uuid()), j.Task, "--session-id"
	} else if err != nil {
		return err
	}
	env := append(slices.Clone(session.Env), "ANTHROPIC_API_KEY="+s.Way.Rules[len(s.Way.Rules)-1].Placeholder,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1", "BASH_MAX_TIMEOUT_MS=600000", "TMPDIR=/work/tmp", "IS_SANDBOX=1")
	for _, pair := range j.Env { // whom the commits are from
		if strings.HasPrefix(pair, "GIT_AUTHOR_") || strings.HasPrefix(pair, "GIT_COMMITTER_") {
			env = append(env, pair)
		}
	}
	// The sandbox is the wall, so Claude Code needs none of its own. The pass
	// comes before the prompt, because every program here can see arguments.
	cmd := s.Tool.Command(ctx, s.Name, env, "sh", "-c", `cd /work/repo && IFS= read -r DELTA_FLUME_PASS && export DELTA_FLUME_PASS && echo $$ > /work/.door/agent && exec "$@"`, "sh",
		"claude", "--print", "--output-format", "stream-json", "--verbose", "--dangerously-skip-permissions",
		"--setting-sources", "", "--strict-mcp-config", "--tools", "Bash,Read,Edit,Write,Glob,Grep,Task,TodoWrite", how, string(id))
	cmd.Stdin = strings.NewReader(pass + "\n" + prompt)
	// Claude Code saves its conversation when it is asked to end, and the next
	// run goes on from there. So the node's signal, which is for the whole
	// group, does not go straight to it.
	cmd.SysProcAttr, cmd.WaitDelay = &syscall.SysProcAttr{Setpgid: true}, toEnd
	cmd.Cancel = func() error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), toAsk)
		defer cancel()
		asked := make(chan error, 1)
		go func() {
			_, _, err := box.Run(ctx, s.Tool, s.Name, nil, nil, "sh", "-c", `kill -TERM "$(cat /work/.door/agent)"`)
			asked <- err
		}()
		select { // the sandbox decides how long an answer takes
		case err := <-asked:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	room := &room{left: maxLog}
	cmd.Stdout = &started{to: limited{os.Stdout, room}, file: file, id: id}
	cmd.Stderr = limited{os.Stderr, room}
	return cmd.Run()
}

// room is how much an agent may still write to the node's log in this run, all
// its output together.
type room struct {
	mu   sync.Mutex
	left int
}

var maxLog = 256 << 20

type limited struct {
	to io.Writer
	*room
}

func (l limited) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.left -= len(p); l.left < 0 {
		return 0, errors.New("the agent writes too much")
	}
	return l.to.Write(p)
}

// started notes the conversation once Claude Code has begun it. One that never
// began cannot go on.
type started struct {
	to   io.Writer
	file string
	id   []byte
	done bool
}

func (s *started) Write(p []byte) (int, error) {
	if !s.done && bytes.Contains(p, []byte(`"type":"assistant"`)) {
		s.done = os.WriteFile(s.file, s.id, 0o600) == nil
	}
	return s.to.Write(p)
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Sweep is node.Sweeper's.
func (r Runner) Sweep(ctx context.Context, runs string) error {
	tool := box.Tools[r.Tool]
	if tool == nil {
		return fmt.Errorf("there is no sandbox tool %q", r.Tool)
	}
	_, err := Sweep(ctx, tool, runs)
	return err
}

// Sweep removes this node's sandboxes whose unit has no folder any more, and
// puts those to sleep that a run has left awake. runs has the units' folders.
func Sweep(ctx context.Context, t box.Tool, runs string) (removed []string, err error) {
	// The sandboxes come first: a unit that begins now has its folder before
	// its sandbox.
	all, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	awake, err := t.Awake(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := os.ReadDir(runs)
	if err != nil && !errors.Is(err, os.ErrNotExist) { // without any, no unit is left
		return nil, err
	}
	units := map[string]string{}
	for _, f := range folders {
		folder := filepath.Join(runs, f.Name())
		units[NameFor(folder)] = folder
	}
	var failed []error
	for _, name := range all {
		if !strings.HasPrefix(name, prefix(runs)) {
			continue
		}
		folder, stays := units[name]
		switch {
		case !stays:
			removed = append(removed, name)
			failed = append(failed, t.Remove(ctx, name))
		case slices.Contains(awake, name):
			held, err := lock.Take(filepath.Join(folder, "lock"))
			if err != nil {
				continue // a run has it
			}
			// A run that begins waits 5 seconds for the lock.
			brief, cancel := context.WithTimeout(ctx, 4*time.Second)
			failed = append(failed, t.Stop(brief, name), held.Close())
			cancel()
		}
	}
	return removed, errors.Join(failed...)
}

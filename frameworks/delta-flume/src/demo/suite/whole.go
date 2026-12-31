package suite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/boxed"
	"github.com/jonaswahringer/delta-flume/src/demo/fake"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// desk is a server with one piece of work at a time, and the place where the
// pull requests arrive.
type desk struct {
	mu    sync.Mutex
	work  []api.Work
	heard []string
	prs   []output.Proposal
}

func (d *desk) note(run api.Run, what string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	// As on the server, only the first word about how a run ended counts.
	if i := slices.IndexFunc(d.work, func(w api.Work) bool { return w.Run == run }); i >= 0 {
		d.heard, d.work = append(d.heard, what), slices.Delete(d.work, i, i+1)
	}
	return nil
}

func (d *desk) Sync(_ context.Context, r api.Report) (api.Plan, error) {
	for _, e := range r.Ended {
		d.note(e.Run, "ended: "+e.Reason)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return api.Plan{Work: slices.Clone(d.work)}, nil
}
func (d *desk) Done(_ context.Context, run api.Run) error     { return d.note(run, "done") }
func (d *desk) Ask(_ context.Context, a api.Asked) error      { return d.note(a.Run, "asked: "+a.Question) }
func (d *desk) HandIn(context.Context, api.HandedIn) error    { return nil }
func (d *desk) Vessels(context.Context) ([]api.Vessel, error) { return nil, nil }
func (d *desk) Propose(_ context.Context, p output.Proposal) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prs = append(d.prs, p)
	return "https://github.example/pr/1", nil
}

func (d *desk) give(w api.Work) { d.mu.Lock(); d.work = append(d.work, w); d.mu.Unlock() }

// hears waits for the next word about a run.
func (d *desk) hears(ctx context.Context, n int) (string, error) {
	for {
		d.mu.Lock()
		if len(d.heard) >= n {
			defer d.mu.Unlock()
			return d.heard[n-1], nil
		}
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", fail("no word about run %d", n)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// plant is the real node of delta-flume with one project, and stand-ins for
// the server, GitHub and the model.
type plant struct {
	*desk
	ctx    context.Context
	folder string
	tool   box.Tool
	runner boxed.Runner
	key    unit.Key
	model  *fake.Model
	say    func(string)
	began  time.Time
	// stop ends the node that runs now.
	stop func() error
}

// build makes a plant. The line of shell makes the project, as ./origin.
func build(ctx context.Context, tool string, spec box.Spec, self string, key unit.Key, project string, say func(string)) (*plant, func(), error) {
	folder, err := os.MkdirTemp("", "whole-*")
	if err != nil {
		return nil, nil, err
	}
	folder, _ = filepath.EvalSymlinks(folder)
	model := &fake.Model{Login: RealLogin}
	at := httptest.NewServer(model)
	p := &plant{desk: new(desk), ctx: ctx, folder: folder, tool: box.Tools[tool], key: key, model: model, say: say, stop: func() error { return nil },
		runner: boxed.Runner{Self: []string{self, "work"}, Tool: tool, Spec: spec, Login: RealLogin, Model: at.URL}}
	end := func() { // whatever happens, no sandbox stays
		p.stop()
		p.forget()
		boxed.Sweep(context.WithoutCancel(ctx), p.tool, p.runs())
		at.Close()
		os.RemoveAll(folder)
	}
	if _, err := p.sh(project); err != nil {
		end()
		return nil, nil, err
	}
	p.start()
	p.began = time.Now()
	return p, end, nil
}

func (p *plant) runs() string { return filepath.Join(p.folder, "node", "runs") }

// forget removes the folders of all units.
func (p *plant) forget() error {
	return errors.Join(os.RemoveAll(p.runs()), os.MkdirAll(p.runs(), 0o700))
}

func (p *plant) sh(line string) (string, error) {
	cmd := exec.CommandContext(p.ctx, "sh", "-ec", line)
	cmd.Dir = p.folder
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fail("%s: %v: %s", line, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func (p *plant) start() {
	running, cancel := context.WithCancel(p.ctx)
	ended := make(chan error, 1)
	go func() { ended <- runNode(running, p.desk, p.runner, filepath.Join(p.folder, "node")) }()
	p.stop = sync.OnceValue(func() error { cancel(); return <-ended })
}

// work gives the node a run of the unit.
func (p *plant) work(run int, task string) {
	p.give(api.Work{Run: api.Run{Key: p.key, Run: run}, Repo: filepath.Join(p.folder, "origin"), Branch: p.key.Branch(1), Allowance: 60, Outputs: []string{"pull_request"},
		Task: task, Update: "There are news."})
}

// step says what was just done, and how long it took.
func (p *plant) step(what string) {
	p.say(fmt.Sprintf("%s (%s)", what, time.Since(p.began).Round(100*time.Millisecond)))
	p.began = time.Now()
}

func (p *plant) log() string {
	text, _ := p.sh(`tail -c 300 node/runs/*/log 2>/dev/null; tail -3 node/runs/*/door.log`)
	return text + "\nthe agent saw: " + strings.Join(p.model.Seen, "\n---\n")
}

// Whole is the real node with sandboxed agents: a pull request, then a review
// with news on the main branch, then a node that stops in the middle, and at
// the end the cleaning up.
func Whole(ctx context.Context, tool string, spec box.Spec, self string, say func(string)) error {
	key := unit.Key{Vessel: "maintenance", Project: "shop", Instance: "dependencies", Subject: "lodash"}
	p, end, err := build(ctx, tool, spec, self, key, `git init -q -b main work && cd work && echo '{"name":"shop","dependencies":{"lodash":"4.17.20"},"scripts":{"test":"node test.js"}}' > package.json && echo 'require("assert").equal(require("lodash").sum([2, 3]), 5)' > test.js && echo node_modules > .gitignore && git add . && git commit -qm shop && git clone -q --bare . ../origin && git remote add origin ../origin`, say)
	if err != nil {
		return err
	}
	defer end()
	model, t := p.model, p.tool

	// 1. The first run hands in a pull request.
	model.Steps = []fake.Step{
		fake.Bash("npm install --no-audit --no-fund lodash@4.17.21 2>&1 | tail -1 && npm test"),
		fake.Bash("git add -A && git commit -qm 'lodash is now 4.17.21' && echo 'The tests pass.' > /work/tmp/body && flume pr --title 'lodash is now 4.17.21' --body-file /work/tmp/body && flume done"),
	}
	p.work(1, "Update lodash.")
	if word, err := p.hears(ctx, 1); err != nil || word != "done" {
		return fail("run 1: %q %v\n%s", word, err, p.log())
	}
	files, err := p.sh(`git -C origin log --format=%an:%s ` + key.Branch(1) + ` -1; git -C origin show ` + key.Branch(1) + `:package.json`)
	if err != nil || !strings.Contains(files, "4.17.21") || len(p.prs) != 1 {
		return fail("the branch is not on origin: %v %s %v", err, files, p.prs)
	}
	p.step("a pull request, pushed by the node")

	// An agent that has said that it is done may still be on its way out, and
	// would take the next one's steps.
	name := boxed.NameFor(filepath.Join(p.runs(), strings.ReplaceAll(strings.TrimPrefix(key.Branch(1), "vessel/"), "/", "_")))
	rests := func() {
		for range 200 {
			if awake, err := t.Awake(ctx); err != nil || !slices.Contains(awake, name) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// 2. The main branch moves on, and the same conversation goes on.
	if _, err := p.sh(`cd work && echo hello > news && git add . && git commit -qm news && git push -q origin main`); err != nil {
		return err
	}
	rests()
	model.Steps = append(model.Steps,
		fake.Bash("git fetch origin && git merge -q --no-edit origin/HEAD && cat news && ls node_modules | wc -l"),
		fake.Bash("echo more >> news && git commit -qam 'more news' && flume pr --title 'lodash is now 4.17.21' --body-file /work/tmp/body && flume done"))
	p.work(2, "Update lodash.")
	if word, err := p.hears(ctx, 2); err != nil || word != "done" {
		return fail("run 2: %q %v\n%s", word, err, p.log())
	}
	if text, err := p.sh(`git -C origin show ` + key.Branch(1) + `:news`); err != nil || text != "hello\nmore" || len(p.prs) != 2 {
		return fail("the update is not on origin: %v %q", err, text)
	}
	if last := strings.Join(model.Seen, "\n"); !strings.Contains(last, "hello") {
		return fail("it did not see the news: %s", last)
	}
	p.step("news from the main branch, in the same conversation and with its files")

	// 3. The node stops while the agent works, and another one goes on.
	rests()
	model.Steps = append(model.Steps, fake.Bash("echo half > /work/repo/half; sleep 300"))
	p.work(3, "Update lodash.")
	for { // a macOS sandbox needs half a minute to wake up
		if text, err := p.sh(`grep -c 'sleep 300' node/runs/*/log || true`); err != nil {
			return err
		} else if text != "0" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	if err := p.stop(); err != nil {
		return err
	}
	if awake, err := t.Awake(ctx); err != nil || slices.Contains(awake, name) {
		return fail("the sandbox is still awake after the node has stopped: %v\n%s", err, p.log())
	}
	p.step("the node stops in the middle, and its sandbox sleeps")
	// Claude Code adds a word of its own about the step that was cut off.
	seen := len(model.Seen)
	last := fake.Bash(`flume ask --question "is $(cat /work/repo/half) enough?"`)
	model.Steps = append(model.Steps[:seen:seen], last, last)
	p.start()
	if word, err := p.hears(ctx, 3); err != nil || word != "asked: is half enough?" {
		return fail("run 3 again: %q %v\n%s", word, err, p.log())
	}
	p.step("a new node goes on with the unfinished work, and the agent asks about it")

	// 4. The login and the door's log, and nothing is left behind.
	if out, err := p.sh(`grep -rl ` + RealLogin + ` node/runs node/clones || true`); err != nil || out != "" {
		return fail("the login is in %s %v", out, err)
	}
	if out, err := p.sh(`cat node/runs/*/door.log`); err != nil || !json.Valid([]byte(strings.SplitN(out, "\n", 2)[0])) {
		return fail("the door kept no log: %v", err)
	}
	if err := p.stop(); err != nil {
		return err
	}
	if err := p.forget(); err != nil {
		return err
	}
	p.start()
	for range 200 {
		if all, err := t.List(ctx); err != nil {
			return err
		} else if !slices.Contains(all, name) {
			p.step("the unit's folder is gone, so the node removes its sandbox")
			return p.stop()
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fail("the node did not remove the sandbox")
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

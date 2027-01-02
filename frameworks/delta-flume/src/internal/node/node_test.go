package node

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/client"
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
	"github.com/jonaswahringer/delta-flume/src/internal/steps"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// TestMain makes this program the flume command when an agent calls it.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "flume" {
		grace = 200 * time.Millisecond
		lookEvery, minute = 50*time.Millisecond, time.Second
		sweepEvery = 20 * time.Millisecond
		os.Setenv("A_SECRET", "x") // which no agent may see
		var err error
		if temps, err = os.MkdirTemp(temps, "dfl-test-"); err != nil {
			panic(err)
		}
		code := m.Run()
		remove(temps)
		os.Exit(code)
	}
	a, err := client.NewAgent()
	if err != nil {
		panic(err)
	}
	var url string
	switch ctx := context.Background(); os.Args[1] {
	case "done":
		err = a.Done(ctx)
	case "ask":
		err = a.Ask(ctx, os.Args[2])
	case "pr":
		var pack []byte
		if pack, err = repo.Pack(ctx, "."); err == nil {
			err = a.PR(ctx, api.Change{Title: os.Args[2], Body: os.Args[3], Pack: pack})
		}
	case "vessels":
		var all []api.Vessel
		if all, err = a.Vessels(ctx); err == nil {
			url = all[0].Type
		}
	case "propose":
		err = a.Propose(ctx, unit.Route{Key: unit.Key{Vessel: "v", Project: "p", Instance: "i", Subject: os.Args[2]}, Priority: unit.Low})
	case "report":
		url, err = a.Report(ctx, api.Document{Name: os.Args[2], Text: os.Args[3]})
	}
	fmt.Println(url)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

// server gives the node one piece of work until it hears that it ended.
type server struct {
	mu    sync.Mutex
	work  []api.Work
	heard []string
	away  int // how many more calls fail
	// chokes is on an output that it cannot take in for now.
	chokes string
	// finished are branches that nobody needs any more.
	finished []string
	// old: it does not know that nodes say what they hold. holds is true once
	// one has said so.
	old, holds bool
}

func (s *server) Sync(_ context.Context, r api.Report) (api.Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away > 0 {
		s.away--
		return api.Plan{}, errors.New("no server answers")
	}
	s.holds = len(r.Holds) > 0
	if s.old && s.holds {
		return api.Plan{}, new(client.Refused)
	}
	for _, e := range r.Ended {
		s.end(e.Run, "ended: "+e.Reason)
	}
	if s.old {
		return api.Plan{Work: slices.Clone(s.work)}, nil
	}
	return api.Plan{Work: slices.Clone(s.work), Finished: append([]string{}, s.finished...)}, nil
}

func (s *server) Done(_ context.Context, run api.Run) error { return s.said(run, "done") }

func (s *server) Ask(_ context.Context, a api.Asked) error {
	return s.said(a.Run, "asked: "+a.Question)
}

func (s *server) HandIn(_ context.Context, o api.HandedIn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away > 0 {
		s.away--
		return errors.New("no server answers")
	}
	if s.chokes != "" && strings.Contains(o.URL, s.chokes) {
		return errors.New("GitHub is away")
	}
	if o.Kind == output.Route {
		o.URL = o.Route.Key.String()
	}
	s.heard = append(s.heard, o.Kind+": "+o.URL)
	return nil
}

func (s *server) Vessels(context.Context) ([]api.Vessel, error) {
	return []api.Vessel{{Type: "maintenance@1"}}, nil
}

func (s *server) said(run api.Run, what string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away > 0 {
		s.away--
		return errors.New("no server answers")
	}
	if !s.end(run, what) {
		return new(client.Refused)
	}
	return nil
}

func (s *server) end(run api.Run, what string) bool {
	i := slices.IndexFunc(s.work, func(w api.Work) bool { return w.Run == run })
	if i >= 0 {
		s.work = slices.Delete(s.work, i, i+1)
		s.heard = append(s.heard, what)
	}
	return i >= 0
}

func (s *server) list(w ...api.Work) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.work = w
}

// shell is a runner whose agents are shell scripts. The task is the script,
// and an agent that goes on gets the update as a script.
type shell struct {
	// next is the script of every agent that goes on, if there is one. It can
	// read the update then.
	next string
	// review is the script of the agent that reviews. Each line that it prints
	// is a problem, or a remark when it starts with a dash.
	review string
}

func (s shell) Review(job Job) (*exec.Cmd, error) {
	cmd := exec.Command("sh", "-c", s.review)
	cmd.Dir, cmd.Env, cmd.Stdin = job.Repo, job.Env, strings.NewReader(job.Task)
	return cmd, nil
}

func (shell) Verdict(output []byte) (v Verdict, err error) {
	for line := range strings.Lines(string(output)) {
		line = strings.TrimSpace(line)
		if line == "no verdict" {
			return v, errors.New(line)
		}
		if remark, ok := strings.CutPrefix(line, "-"); ok {
			v.Remarks = append(v.Remarks, remark)
		} else {
			v.Problems = append(v.Problems, line)
		}
	}
	return v, nil
}

// Check has no wall. See the tests of wall.
func (shell) Check(job Job, command string) (*exec.Cmd, error) {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir, cmd.Env = job.Repo, job.Env
	return cmd, nil
}

func (s shell) Write(job Job) (*exec.Cmd, error) {
	script := job.Task
	session := filepath.Join(job.Folder, "session")
	if _, err := os.Stat(session); err == nil {
		script = cmp.Or(s.next, job.Update)
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir, cmd.Env, cmd.Stdin = job.Repo, job.Env, strings.NewReader(job.Update)
	return cmd, os.WriteFile(session, nil, 0o600)
}

func (shell) Problem(output []byte) string {
	_, problem, _ := strings.Cut(string(output), "problem: ")
	return strings.TrimSpace(problem)
}

// services are a place for pull requests and one for reports.
type services struct {
	mu   sync.Mutex
	body string // of the last pull request
}

func (s *services) Propose(_ context.Context, p output.Proposal) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = p.Body
	body, _, _ := strings.Cut(p.Body, "\n")
	return "https://pr/" + p.Base + "/" + p.Title + "/" + body, nil
}

func (*services) Publish(_ context.Context, path string) (string, error) {
	text, err := os.ReadFile(path)
	return "https://report/" + filepath.Base(path) + "/" + string(text), err
}

type world struct {
	*testing.T
	*server
	folder, origin string
	silence        time.Duration
	minFree        int64
	runner         shell
	services       services
	stop           func()
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{T: t, server: new(server), folder: t.TempDir(), origin: t.TempDir(), silence: Silence}
	w.sh("git init -q -b main && echo one > a && git add a && git commit -qm x")
	w.start()
	t.Cleanup(func() { w.stop() })
	return w
}

// sh runs a script in the project's origin.
func (w *world) sh(script string) string {
	w.Helper()
	cmd := exec.Command("sh", "-ec", script)
	cmd.Dir = w.origin
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.Fatalf("%s: %v\n%s", script, err, out)
	}
	return string(out)
}

func (w *world) start() {
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() {
		ended <- Run(ctx, Config{Server: w.server, Runner: w.runner, PullRequests: &w.services, Reports: &w.services, Folder: w.folder, Capacity: 2, Every: 20 * time.Millisecond, Silence: w.silence, MinFree: w.minFree, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}()
	w.stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; err != nil {
			w.Errorf("the node ended: %v", err)
		}
	})
}

func (w *world) one(subject string, run int, task, update string) api.Work {
	k := unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject}
	return api.Work{Run: api.Run{Key: k, Run: run}, Repo: w.origin, Branch: k.Branch(1), Allowance: 60, Outputs: []string{"pull_request", "report"}, Task: task, Update: update}
}

// hears waits until the server has heard all of this, in any order.
func (w *world) hears(want ...string) {
	w.Helper()
	slices.Sort(want)
	var got []string
	if !w.until(func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		got = slices.Sorted(slices.Values(w.heard))
		return len(got) >= len(want)
	}) || !slices.Equal(got, want) {
		w.Fatalf("the server heard %q, want %q", got, want)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.heard = nil
}

func (w *world) until(is func() bool) bool {
	for range 6000 {
		if is() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// file waits until an agent has written a file, and returns what is in it.
func (w *world) file(path string) string {
	w.Helper()
	var text []byte
	if !w.until(func() bool { text, _ = os.ReadFile(path); return len(text) > 0 }) {
		w.Fatalf("%s was not written", path)
	}
	return strings.TrimSpace(string(text))
}

func TestHowRunsEnd(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.away = 5 // the node tells it later
	w.list(w.one("a", 1, `flume done`, ""), w.one("b", 1, `flume ask "MIT or GPL?"; sleep 100`, ""))
	w.hears("done", "asked: MIT or GPL?")
	w.list(w.one("c", 1, `echo "problem: no login"; exit 1`, ""), w.one("d", 1, `exit 0`, ""))
	w.hears("ended: the agent stopped: no login", "ended: the agent stopped without saying that it was finished")
	w.list(w.one("e", 1, `exit 3`, ""))
	w.hears("ended: the agent stopped: exit status 3")
	w.list(w.one("f", 1, `echo "problem: $(head -c 2000000 /dev/zero | tr '\0' x)"`, ""))
	w.hears("ended: " + short("the agent stopped: "+strings.Repeat("x", 600)))
}

// TestOneThingGetsStuck: the server answers, but cannot take in one output.
func TestOneThingGetsStuck(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.chokes = "stuck.html"
	stuck := w.one("a", 1, `flume report stuck.html text; flume done`, "")
	w.list(stuck)
	if !w.until(func() bool { p, _ := steps.Load(w.at(stuck).steps()); return p.Next == steps.HandIn }) {
		t.Fatal("the agent did not get as far")
	}
	w.list(stuck, w.one("b", 1, `flume done`, ""))
	w.hears("done")
	w.mu.Lock()
	w.chokes = ""
	w.mu.Unlock()
	w.hears("report: https://report/stuck.html/text", "done")
}

func TestTheCheckout(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	out := filepath.Join(t.TempDir(), "out")
	branch := w.one("a", 1, "", "").Branch
	say := func(what string) string { return "{ " + what + "; } > '" + out + "' 2>&1; flume done" }

	w.list(w.one("a", 1, `git commit -q --allow-empty -m mine; `+say(`git branch --show-current; cat a; git log -1 --format=%an; env | cut -d= -f1`), ""))
	w.hears("done")
	got := strings.Fields(w.file(out))
	if got[0] != branch || got[1] != "one" {
		t.Errorf("the checkout: got %v", got)
	}
	for _, name := range got {
		if strings.Contains(name, "SECRET") {
			t.Errorf("the agent has the node's environment: %v", got)
		}
	}

	// The next run finds its commit again, and what is new on origin.
	w.sh("echo two > a && git commit -qam two")
	os.Remove(out)
	w.list(w.one("a", 2, "exit 1", `git fetch -q origin; `+say(`git log -1 --format=%s; git show origin/HEAD:a`)))
	w.hears("done")
	if got := w.file(out); got != "mine\ntwo" {
		t.Errorf("the second run: got %q", got)
	}

	// A unit that another node has pushed goes on from there.
	other := w.one("b", 1, say("cat b"), "")
	w.sh("git checkout -q -b '" + other.Branch + "' && echo theirs > b && git add b && git commit -qm b && git checkout -q main")
	os.Remove(out)
	w.list(other)
	w.hears("done")
	if got := w.file(out); got != "theirs" {
		t.Errorf("a branch from another node: got %q", got)
	}

	w.list(func() api.Work {
		x := w.one("c", 1, "exit 0", "")
		x.Key.Project, x.Repo = "gone", "/does/not/exist"
		return x
	}())
	time.Sleep(50 * time.Millisecond) // and it is given time, not reported at once
	w.mu.Lock()
	if len(w.heard) > 0 {
		t.Errorf("one failed try ended the run: %v", w.heard)
	}
	w.mu.Unlock()
}

// TestStopping: an agent and what it has started are gone after the server
// takes its unit away, and after the node stops.
func TestStopping(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	mark := filepath.Join(t.TempDir(), "mark")
	// With -m, what it starts leaves its group, as with Claude Code.
	busy := `trap "" TERM; set -m; (while :; do echo x >> '` + mark + `'; sleep 0.05; done) & echo first > '` + mark + `.on'; wait`
	quiet := func(when string) {
		t.Helper()
		size := func() int64 { info, _ := os.Stat(mark); return info.Size() }
		before := size()
		time.Sleep(300 * time.Millisecond)
		if size() != before {
			t.Errorf("%s: something of the agent goes on", when)
		}
	}
	w.list(w.one("a", 1, busy, ""))
	w.file(mark)
	w.list()
	var folder = place{filepath.Join(w.folder, "runs", strings.ReplaceAll(strings.TrimPrefix(w.one("a", 1, "", "").Branch, "vessel/"), "/", "_"))}
	gone := func() bool {
		held, err := folder.claim(context.Background())
		if err == nil {
			held.Close()
		}
		return err == nil
	}
	time.Sleep(500 * time.Millisecond)
	if !gone() {
		t.Error("the folder is still in use")
	}
	quiet("taken away")

	// After a restart of the node, the same run goes on with its session.
	w.list(w.one("b", 1, busy, "flume done"))
	os.Remove(mark + ".on")
	w.file(mark + ".on")
	w.stop()
	quiet("the node stopped")
	w.start()
	w.hears("done")
}

// TestAfterACrash: the node died and its agent did not.
func TestAfterACrash(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.stop()
	work := w.one("a", 1, "flume done", "flume done")
	folder := filepath.Join(w.folder, "runs", strings.ReplaceAll(strings.TrimPrefix(work.Branch, "vessel/"), "/", "_"))
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	p := place{folder}
	held, err := p.claim(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	left := exec.Command("sleep", "100")
	left.Dir, left.ExtraFiles, left.SysProcAttr = folder, []*os.File{held}, &syscall.SysProcAttr{Setsid: true}
	if err := left.Start(); err != nil {
		t.Fatal(err)
	}
	held.Close()
	w.list(work)
	w.start()
	w.hears("done")
	if err := left.Wait(); err == nil {
		t.Error("the agent that was left was not stopped")
	}
}

func TestHandingIn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	out := filepath.Join(t.TempDir(), "out")
	say := func(what string) string { return "{ " + what + "; } > '" + out + "' 2>&1; flume done" }
	commit := `echo mine > b; git add b; git commit -qm mine; `

	w.list(w.one("a", 1, commit+`flume pr title body; `+say(`flume report r.html text`), ""))
	w.hears("report: https://report/r.html/text", "pull_request: https://pr/main/title/body", "done")
	branch := w.one("a", 1, "", "").Branch
	if got := w.sh("git show '" + branch + "':b; git branch | wc -l"); strings.Join(strings.Fields(got), " ") != "mine 2" {
		t.Errorf("origin has %q", got)
	}

	for name, tc := range map[string]struct{ script, says string }{
		"nothing committed": {`flume pr title body`, "commit your work first"},
		"no title":          {commit + `flume pr "" body`, "needs a title"},
		"a path as a name":  {`flume report ../x.html text`, "a plain name"},
		"a workflow":        {`mkdir .github; ` + strings.ReplaceAll(commit, " b", " .github/b") + `flume pr title body`, "ask a human to allow it"},
	} {
		os.Remove(out)
		w.list(w.one(strings.ReplaceAll(name, " ", "-"), 1, say(tc.script), ""))
		w.hears("done")
		if got := w.file(out); !strings.Contains(got, tc.says) {
			t.Errorf("%s: got %q, want %q", name, got, tc.says)
		}
	}
	os.Remove(out)
	only := w.one("only", 1, commit+say(`flume pr title body`), "")
	only.Outputs = []string{"report"}
	w.list(only)
	w.hears("done")
	if got := w.file(out); !strings.Contains(got, "does not hand in a pull_request") {
		t.Errorf("an output the vessel does not have: got %q", got)
	}
	sorts := w.one("sorts", 1, commit+say(`flume vessels; flume propose lodash; flume pr title body`), "")
	sorts.Outputs = []string{output.Route}
	w.list(sorts, w.one("curious", 1, `flume vessels > '`+out+`.2' 2>&1; flume done`, ""))
	w.hears("route: v/p/i/lodash", "done", "done")
	if got := w.file(out); !strings.Contains(got, "maintenance@1") || !strings.Contains(got, "does not hand in a pull_request") {
		t.Errorf("an agent that sends work on: got %q", got)
	}
	if got := w.file(out + ".2"); !strings.Contains(got, "does not hand in a route") {
		t.Errorf("another agent learns what goes on in every project: %q", got)
	}
	free := w.one("free", 1, `mkdir .github; `+strings.ReplaceAll(commit, " b", " .github/b")+`flume pr title body; flume done`, "")
	free.MayChangeCI = true
	w.list(free)
	w.hears("pull_request: https://pr/main/title/body", "done")
}

// TestOnlyInItsTurn: an agent can say something only while it writes, and
// nothing after the last.
func TestOnlyInItsTurn(t *testing.T) {
	a := &agent{Work: api.Work{Outputs: []string{output.Report}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := a.begin(filepath.Join(t.TempDir(), "steps.json"), "told"); err != nil {
		t.Fatal(err)
	}
	nothing := func(*steps.Progress) {}
	refused := func(when string) {
		t.Helper()
		if a.may(output.Report) != errSaid || a.says(nothing, false) != errSaid || a.says(nothing, true) != errSaid {
			t.Errorf("%s: it was taken", when)
		}
	}
	refused("before its turn")
	first := a.listen().pass
	if err := errors.Join(a.may(output.Report), a.says(nothing, false), a.may(output.Report), a.says(nothing, true)); err != nil || !a.has(first) {
		t.Fatal(err)
	}
	refused("after the last")
	a.silence()
	if a.has(first) || a.has("") {
		t.Error("a pass works when nobody has a turn")
	}
	if second := a.listen().pass; a.has(first) || !a.has(second) {
		t.Error("the pass of an earlier turn works")
	}
}

// TestHandingInWhileTheServerIsAway: it hears everything later, in order.
func TestHandingInWhileTheServerIsAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	on := filepath.Join(t.TempDir(), "on")
	w.list(w.one("a", 1, `touch '`+on+`'; until [ -f '`+on+`.2' ]; do sleep 0.01; done; flume report 1.html x; flume report 2.html x; flume done`, ""))
	if !w.until(func() bool { _, err := os.Stat(on); return err == nil }) {
		t.Fatal("it did not start")
	}
	w.mu.Lock()
	w.away = 40
	w.mu.Unlock()
	if err := os.WriteFile(on+".2", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	want := []string{"report: https://report/1.html/x", "report: https://report/2.html/x", "done"}
	var got []string
	if !w.until(func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		got = slices.Clone(w.heard)
		return len(got) == 3
	}) || !slices.Equal(got, want) {
		t.Errorf("the server heard %q, want %q", got, want)
	}
}

func TestOldPasses(t *testing.T) {
	w := newWorld(t)
	pass := filepath.Join(t.TempDir(), "pass")
	w.list(w.one("a", 1, `echo "$DELTA_FLUME_AGENT $DELTA_FLUME_PASS" > '`+pass+`'; flume done`, ""))
	w.hears("done")
	address, secret, _ := strings.Cut(w.file(pass), " ")
	for name, value := range map[string]string{"DELTA_FLUME_AGENT": address, "DELTA_FLUME_PASS": secret} {
		t.Setenv(name, value)
	}
	a, err := client.NewAgent()
	if err != nil {
		t.Fatal(err)
	}
	if !w.until(func() bool {
		return a.Done(t.Context()) != nil && strings.Contains(a.Done(t.Context()).Error(), "this run is over")
	}) {
		t.Errorf("the pass of a run that is over: %v", a.Done(t.Context()))
	}
	t.Setenv("DELTA_FLUME_PASS", "wrong")
	if a, _ = client.NewAgent(); a.Done(t.Context()) == nil {
		t.Error("a wrong pass was taken")
	}
}

// at is the folder of a piece of work.
func (w *world) at(work api.Work) place {
	return place{filepath.Join(w.folder, "runs", strings.ReplaceAll(strings.TrimPrefix(work.Branch, "vessel/"), "/", "_"))}
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

// TestFinishedUnits: everything of them goes, and only the server can say so.
func TestFinishedUnits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	// Go makes its modules read-only.
	script := `mkdir -p "$GOPATH/mod" "$TMPDIR/x" && echo x > "$GOPATH/mod/x" && chmod -R a-w "$GOPATH/mod" && flume done`
	t.Cleanup(func() { remove(w.folder) })
	over, unknown := w.one("a", 1, script, ""), w.one("b", 1, script, "")
	w.list(over, unknown)
	w.hears("done", "done")
	end := filepath.Join(t.TempDir(), "end")
	// An agent can have a moment to go when its unit is over already. The name
	// puts it in front of the others, so the node has come by it once they are gone.
	running := w.one("0", 1, `touch ready; until [ -f '`+end+`' ]; do sleep 0.01; done; flume done`, "")
	w.list(running)
	if !w.until(func() bool { return there(filepath.Join(w.at(running).repo(), "ready")) }) {
		t.Fatal("it did not start")
	}
	w.mu.Lock()
	// It can only name what the node has said that it holds.
	w.finished = []string{running.Branch, over.Branch, "vessel/..", "vessel/maintenance/else"}
	w.mu.Unlock()
	if !w.until(func() bool { return !there(w.at(over).folder) && !there(w.at(over).tmp()) }) {
		t.Error("something of a finished unit is left")
	}
	if p := w.at(unknown); !there(p.repo()) || !there(p.cache()) || !there(p.tmp()) || !there(filepath.Join(w.folder, "clones")) {
		t.Error("something else went with it")
	}
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.hears("done") // and was not killed
	if !w.until(func() bool { return !there(w.at(running).folder) }) {
		t.Error("the folder stays after its agent has ended")
	}
}

// TestASweepAndAnAgent: they are never in the same folder, whatever the server
// says while a sweep goes on.
func TestASweepAndAnAgent(t *testing.T) {
	t.Parallel()
	s := new(server)
	n := &Node{Config: Config{Server: s, Runner: shell{}, Folder: t.TempDir(), Capacity: 2, MinFree: 1 << 62, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, wake: make(chan struct{}, 1), mayAsk: true}
	n.clones = newClones(n.Folder)
	defer n.stopAll()
	sync := func(finished []string, work ...api.Work) {
		t.Helper()
		s.finished, s.work, n.swept = finished, work, time.Now()
		if err := n.sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	work := api.Work{Run: api.Run{Run: 1}, Branch: "vessel/v/i/a-1", Repo: filepath.Join(n.Folder, "none")}
	p := n.place(work.Branch)
	other := t.TempDir()
	if err := errors.Join(os.MkdirAll(filepath.Join(p.cache(), "x"), 0o700), os.Mkdir(filepath.Join(other, "trash"), 0o700), os.Symlink(other, filepath.Join(n.runs(), "v_i_link-1"))); err != nil {
		t.Fatal(err)
	}
	// expect says what a sweep may remove that comes to the folder now.
	expect := func(when string, all, downloads bool) {
		t.Helper()
		nothing := func(func() bool) {}
		if a, d := n.alone(p, n.over(p), nothing), n.alone(p, n.waits(p), nothing); a != all || d != downloads {
			t.Errorf("%s: a sweep may remove everything: %v, the downloads: %v", when, a, d)
		}
	}
	sync([]string{work.Branch})
	expect("a finished unit", true, true)
	sync([]string{"vessel/v_i/a-1"})
	expect("another name for the same folder", false, true)
	sync(nil)
	expect("the server has taken it back", false, true)

	// The server can have a unit as running and be unable to say what to do.
	sync([]string{work.Branch}, work)
	expect("a unit that waits for its task", false, false)
	n.swept = time.Time{}
	n.sweep(t.Context(), n.held())
	n.sweeping.Wait()
	if !there(filepath.Join(p.cache(), "x")) {
		t.Error("it lost its downloads")
	}
	if !there(filepath.Join(other, "trash")) {
		t.Error("a sweep went through a link")
	}

	// The server needs the unit again after a sweep has come to its folder.
	again := func(still func() bool) func() bool {
		return func() bool {
			if _, err := lock.Take(p.lock()); !errors.Is(err, lock.ErrHeld) {
				t.Errorf("it asks before it has the folder: %v", err)
			}
			sync(nil, work)
			return still()
		}
	}
	sync([]string{work.Branch})
	n.alone(p, n.over(p), func(still func() bool) {
		if err := p.discard(t.Context(), again(still)); err != nil {
			t.Error(err)
		}
	})
	sync(nil)
	n.alone(p, n.waits(p), func(still func() bool) {
		if moved, err := p.moveOut(t.Context(), again(still)); moved || err != nil || p.missing() != "" {
			t.Errorf("moved: %v, %v; the agent hears %q", moved, err, p.missing())
		}
	})
	if !there(filepath.Join(p.cache(), "x")) {
		t.Error("a unit that is needed again has lost something")
	}

	sync(nil)
	work.Task = "true"
	n.alone(p, n.waits(p), func(func() bool) {
		sync(nil, work)
		if len(n.all()) != 0 {
			t.Error("an agent started in a folder that a sweep is in")
		}
	})
	sync(nil, work)
	if len(n.all()) != 1 {
		t.Error("it does not start after the sweep")
	}
	sync([]string{work.Branch}) // it still has a moment to go
	expect("an agent is there", false, false)
}

// TestAnOlderServer: a node gets its work from one, whichever is updated first.
func TestAnOlderServer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.list(w.one("a", 1, `flume done`, ""))
	w.hears("done")
	holds := func(want bool) func() bool {
		return func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.holds == want }
	}
	if !w.until(holds(true)) {
		t.Error("the node does not say what it holds")
	}
	w.mu.Lock()
	w.old = true
	w.mu.Unlock()
	if !w.until(holds(false)) {
		t.Error("the node goes on with what the server refuses")
	}
	w.list(w.one("b", 1, `flume done`, ""))
	w.hears("done")
	if !holds(false)() {
		t.Error("the node tries it again and again")
	}
}

// TestAFullDisk: an agent at work loses nothing, and one that comes back finds
// its work, and hears what is gone.
func TestAFullDisk(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.stop()
	w.minFree = 1 << 62
	w.start()
	go_, seen := filepath.Join(t.TempDir(), "go"), filepath.Join(t.TempDir(), "seen")
	install := `mkdir -p "$GOPATH/mod" && echo node_modules > .gitignore && mkdir -p "web app/node_modules/.bin" && echo x > "web app/node_modules/.bin/x"`
	work := w.one("a", 1, install+` && echo mine > work && touch ready && until [ -f '`+go_+`' ]; do sleep 0.01; done; flume ask why`, "cat > '"+seen+"' <<'END'")
	installed := filepath.Join(w.at(work).repo(), "web app", "node_modules")
	w.list(work)
	if !w.until(func() bool { return there(filepath.Join(w.at(work).repo(), "ready")) }) {
		t.Fatal("it did not start")
	}
	time.Sleep(10 * sweepEvery)
	if !there(installed) {
		t.Error("an agent at work lost its packages")
	}
	if err := os.WriteFile(go_, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.hears("asked: why")
	if !w.until(func() bool { return !there(installed) && !there(w.at(work).trash()) }) {
		t.Error("its packages are still there while it waits")
	}
	work.Run.Run = 2
	w.list(work)
	w.hears("ended: the agent stopped without saying that it was finished")
	if got := w.file(seen); !strings.Contains(got, "\n- web app/node_modules\n- what package managers keep") || w.file(filepath.Join(w.at(work).repo(), "work")) != "mine" {
		t.Errorf("the agent heard %q", got)
	}
	os.Remove(seen)
	work.Run.Run, work.Update = 3, "echo nothing; cat > '"+seen+"' <<'END'\nagain"
	w.list(work)
	w.hears("ended: the agent stopped without saying that it was finished")
	if got := w.file(seen); got != "again" {
		t.Errorf("it heard it twice: %q", got)
	}
}

// TestMakeRoom: what was used longest ago goes first, and only until there is
// room.
func TestMakeRoom(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		full int // for how many looks the disk is
		left []string
	}{
		"room enough": {0, []string{"busy", "middle", "new", "old"}},
		"a little":    {2, []string{"busy", "middle", "new"}}, // of the busy one nothing goes
		"more":        {3, []string{"busy", "new"}},
		"never":       {100, []string{"busy"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := &world{T: t, origin: t.TempDir()}
			var waiting []place
			for i, name := range []string{"new", "middle", "old", "busy"} {
				p := place{filepath.Join(w.origin, name)}
				w.sh("git init -q " + name + "/repo && cd " + name + " && touch log && mkdir -p cache/x repo/dist repo/src && cd repo && echo dist > .gitignore && touch dist/x src/x && git add .gitignore")
				used := time.Now().Add(-time.Duration(i) * time.Hour)
				if err := os.Chtimes(p.log(), used, used); err != nil {
					t.Fatal(err)
				}
				waiting = append(waiting, p)
			}
			held, err := waiting[3].claim(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer held.Close()
			looks := 0
			moveOut := func(p place) (bool, error) { return p.moveOut(t.Context(), func() bool { return true }) }
			cleared, err := makeRoom(t.Context(), waiting, func() (bool, error) { looks++; return looks <= tc.full, nil }, moveOut)
			if err != nil || cleared != 4-len(tc.left) {
				t.Errorf("cleared %d units: %v", cleared, err)
			}
			var left []string
			for _, p := range waiting {
				dist, cache := there(filepath.Join(p.repo(), "dist")), there(p.cache())
				if dist {
					left = append(left, filepath.Base(p.folder))
				}
				if dist != cache || dist != (p.missing() == "") || !there(filepath.Join(p.repo(), "src", "x")) || !there(p.log()) || there(p.trash()) {
					t.Errorf("%s has lost something else, or not everything", p.folder)
				}
			}
			if slices.Sort(left); !slices.Equal(left, tc.left) {
				t.Errorf("left are %v, want %v", left, tc.left)
			}
			bare := place{filepath.Join(w.origin, "bare")} // it has no checkout yet
			if err := os.Mkdir(bare.folder, 0o700); err != nil {
				t.Fatal(err)
			}
			waiting = append(waiting, bare)
			looks = 0
			if again, err := makeRoom(t.Context(), waiting, func() (bool, error) { looks++; return looks <= tc.full && tc.full == 100, nil }, moveOut); err != nil || again != 0 {
				t.Errorf("cleared %d units that had nothing left: %v", again, err)
			}
		})
	}
}

func TestTemporaryFolder(t *testing.T) {
	t.Parallel()
	if real := filepath.Join(realTemps(), "dfl-0123456789"); len(real) > 31 {
		t.Errorf("%s is too long for Claude Code", real)
	}
	p, other := place{"/x/runs/a"}, place{"/y/runs/a"}
	if err := errors.Join(p.makeTmp(), p.makeTmp()); err != nil || p.tmp() == other.tmp() {
		t.Errorf("made %s twice: %v", p.tmp(), err)
	}
	// Someone else can be there first.
	if err := os.Symlink(t.TempDir(), other.tmp()); err != nil {
		t.Fatal(err)
	}
	if err := other.makeTmp(); err == nil {
		t.Errorf("the link %s was taken", other.tmp())
	}
	// An agent can open its own, and must still be able to go on.
	planted := filepath.Join(p.tmp(), "planted")
	if err := errors.Join(os.WriteFile(planted, nil, 0o600), os.Chmod(p.tmp(), 0o777), p.makeTmp()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(planted); err == nil || p.ownTmp().Mode().Perm() != 0o700 {
		t.Errorf("it is still open, or has what was put into it: %v", err)
	}
}

// TestLeftInTheTemporaryFolder is about a process that is only there.
func TestLeftInTheTemporaryFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.list(w.one("a", 1, `cd "$TMPDIR"; chmod 755 .; sleep 98765 >out 2>&1 </dev/null & echo $! >pid; flume done`, ""))
	w.hears("done")
	p := place{filepath.Join(w.folder, "runs", "maintenance_tiro_dependencies_a-1")}
	if found, _ := filepath.Glob(filepath.Join(w.folder, "runs", "*")); len(found) == 1 {
		p.folder = found[0]
	}
	pid, err := strconv.Atoi(w.file(filepath.Join(p.tmp(), "pid")))
	if err != nil {
		t.Fatal(err)
	}
	if !w.until(func() bool { return syscall.Kill(pid, 0) != nil }) {
		t.Error("it is still running")
	}
}

// TestSilence: an agent that hangs is stopped, one that goes on printing is
// not, and what the first one has done stays for the next run.
func TestSilence(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.stop()
	w.silence = 4 * time.Second
	w.start()
	w.list(
		w.one("hangs", 1, `git commit -q --allow-empty -m mine; sleep 100`, ""),
		w.one("prints", 1, `for i in 1 2 3 4 5 6; do echo $i; sleep 1; done; flume done`, ""),
	)
	w.hears("ended: the agent was stopped: it was silent for "+spell(w.silence), "done")
	w.list(w.one("hangs", 2, "exit 1", `git log -1 --format=%s | grep -q mine && flume done`))
	w.hears("done")
}

// TestAllowance: what the server allows a unit gets to the watcher.
func TestAllowance(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	busy := w.one("busy", 1, `while :; do echo x; sleep 0.1; done`, "")
	busy.Allowance = 1
	w.list(busy)
	w.hears("ended: the agent was stopped: it worked for 1.5s, and 1s are planned for a unit like this")
}

func TestLimit(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	ctx, stop := context.WithCancel(t.Context())
	go func() { // it is never silent
		for ctx.Err() == nil {
			file, _ := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			fmt.Fprintln(file, "x")
			file.Close()
			time.Sleep(10 * time.Millisecond)
		}
	}()
	var why error
	began := time.Now()
	watch(ctx, func(err error) { why = err }, log, Silence, 400*time.Millisecond, 0)
	stop()
	if took := time.Since(began); took < 600*time.Millisecond || why == nil || !strings.Contains(why.Error(), "it worked for 600ms") {
		t.Errorf("after %s: %v", took, why)
	}

	// Without an allowance only silence counts, and the end of the run ends it.
	short, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	watch(short, func(err error) { t.Errorf("gave up: %v", err) }, log, Silence, 0, time.Hour)
}

func TestSpell(t *testing.T) {
	for d, want := range map[time.Duration]string{2 * time.Hour: "2 h", 3 * time.Hour: "3 h", 90 * time.Minute: "90 min", 20 * time.Minute: "20 min", 10 * time.Second: "10s"} {
		if got := spell(d); got != want {
			t.Errorf("%s: got %q, want %q", d, got, want)
		}
	}
}

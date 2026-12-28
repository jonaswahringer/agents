package node

import (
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
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// TestMain makes this program the flume command when an agent calls it.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "flume" {
		grace = 200 * time.Millisecond
		lookEvery, minute = 50*time.Millisecond, time.Second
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
			url, err = a.PR(ctx, api.Change{Title: os.Args[2], Body: os.Args[3], Pack: pack})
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
}

func (s *server) Sync(_ context.Context, r api.Report) (api.Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.away > 0 {
		s.away--
		return api.Plan{}, errors.New("no server answers")
	}
	for _, e := range r.Ended {
		s.end(e.Run, "ended: "+e.Reason)
	}
	return api.Plan{Work: slices.Clone(s.work)}, nil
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
type shell struct{}

func (shell) Command(job Job) (*exec.Cmd, error) {
	script := job.Task
	session := filepath.Join(job.Folder, "session")
	if _, err := os.Stat(session); err == nil {
		script = job.Update
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir, cmd.Env = job.Repo, job.Env
	return cmd, os.WriteFile(session, nil, 0o600)
}

func (shell) Problem(output []byte) string {
	_, problem, _ := strings.Cut(string(output), "problem: ")
	return strings.TrimSpace(problem)
}

// services are a place for pull requests and one for reports.
type services struct{}

func (services) Propose(_ context.Context, p output.Proposal) (string, error) {
	return "https://pr/" + p.Base + "/" + p.Title + "/" + p.Body, nil
}

func (services) Publish(_ context.Context, path string) (string, error) {
	text, err := os.ReadFile(path)
	return "https://report/" + filepath.Base(path) + "/" + string(text), err
}

type world struct {
	*testing.T
	*server
	folder, origin string
	silence        time.Duration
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
		ended <- Run(ctx, Config{Server: w.server, Runner: shell{}, PullRequests: services{}, Reports: services{}, Folder: w.folder, Capacity: 2, Every: 20 * time.Millisecond, Silence: w.silence, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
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
	for range 1500 {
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
	stuck := w.one("a", 1, `flume report stuck.html text; flume done; echo > said`, "")
	w.list(stuck)
	w.file(filepath.Join(w.folder, "runs", strings.ReplaceAll(strings.TrimPrefix(stuck.Branch, "vessel/"), "/", "_"), "repo", "said"))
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

	w.list(w.one("a", 1, commit+`flume report r.html text; `+say(`flume pr title body`), ""))
	w.hears("report: https://report/r.html/text", "pull_request: https://pr/main/title/body", "done")
	if got := w.file(out); got != "https://pr/main/title/body" {
		t.Errorf("the agent got %q", got)
	}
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

func TestNothingAfterTheEnd(t *testing.T) {
	a := &agent{Work: api.Work{Outputs: []string{output.Report}}}
	heard := func(context.Context) error { return nil }
	if err := errors.Join(a.may(output.Report), a.says(t.Context(), heard, false), a.may(output.Report), a.says(t.Context(), heard, true)); err != nil {
		t.Fatal(err)
	}
	if a.may(output.Report) != errSaid || a.says(t.Context(), heard, false) != errSaid || a.says(t.Context(), heard, true) != errSaid {
		t.Error("the agent can say more after the last")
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

func TestSweep(t *testing.T) {
	t.Parallel()
	runs := t.TempDir()
	for _, name := range []string{"old", "new", "used", "unfinished"} {
		p := place{filepath.Join(runs, name)}
		if err := errors.Join(p.makeTmp(), os.MkdirAll(filepath.Join(p.cache(), "mod"), 0o700), os.MkdirAll(filepath.Join(p.tmp(), "mod", "x"), 0o700), os.Chmod(filepath.Join(p.tmp(), "mod"), 0o500)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.cache(), "mod", "x"), nil, 0o400); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.Chmod(filepath.Join(p.cache(), "mod"), 0o500), os.WriteFile(p.log(), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
		if name != "new" {
			long := time.Now().Add(-time.Hour)
			if err := os.Chtimes(p.log(), long, long); err != nil {
				t.Fatal(err)
			}
		}
	}
	held, err := place{filepath.Join(runs, "used")}.claim(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := sweep(t.Context(), runs, map[string]bool{filepath.Join(runs, "unfinished"): true}, time.Now().Add(-time.Minute)); err != nil {
		t.Error(err)
	}
	for name, want := range map[string]bool{"old": false, "new": true, "used": true, "unfinished": true} {
		if got := (place{filepath.Join(runs, name)}).ownTmp() != nil; got != want {
			t.Errorf("the temporary folder of %s is there: %v, want %v", name, got, want)
		}
	}
	left, _ := os.ReadDir(runs)
	var names []string
	for _, one := range left {
		names = append(names, one.Name())
		os.Chmod(filepath.Join(runs, one.Name(), "cache", "mod"), 0o700) // so the test can clean up
	}
	if !slices.Equal(names, []string{"new", "unfinished", "used"}) {
		t.Errorf("left are %v", names)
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
	watch(ctx, func(err error) { why = err }, log, Silence, 400*time.Millisecond)
	stop()
	if took := time.Since(began); took < 600*time.Millisecond || why == nil || !strings.Contains(why.Error(), "it worked for 600ms") {
		t.Errorf("after %s: %v", took, why)
	}

	// Without an allowance only silence counts, and the end of the run ends it.
	short, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	watch(short, func(err error) { t.Errorf("gave up: %v", err) }, log, Silence, 0)
}

func TestSpell(t *testing.T) {
	for d, want := range map[time.Duration]string{2 * time.Hour: "2 h", 3 * time.Hour: "3 h", 90 * time.Minute: "90 min", 20 * time.Minute: "20 min", 10 * time.Second: "10s"} {
		if got := spell(d); got != want {
			t.Errorf("%s: got %q, want %q", d, got, want)
		}
	}
}

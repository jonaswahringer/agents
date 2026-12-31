package boxed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/lock"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// told is what programs on this machine can see of the tool's arguments.
var told []string

// folders is a stand-in for a sandbox tool: a sandbox is a folder in place of
// /work, and its programs simply run here. What it knows is in files, so the
// run's own program sees the same.
type folders struct{ root string }

func (f folders) at(name string) string { return filepath.Join(f.root, name) }
func (f folders) Name() string          { return "folders" }
func (f folders) Create(ctx context.Context, name string, _ box.Spec) error {
	if os.Getenv("TEST_STAYS") != "" { // as the program that watches over a sandbox
		stays := exec.Command("sleep", "8")
		stays.Dir, stays.SysProcAttr = "/", &syscall.SysProcAttr{Setsid: true}
		stays.Start()
	}
	bin := filepath.Join(f.at(name), ".door", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return err
	}
	text, _ := os.ReadFile(filepath.Join(f.root, "claude.sh"))
	os.WriteFile(filepath.Join(bin, "claude"), text, 0o700)
	return os.WriteFile(f.at(name)+".awake", nil, 0o600)
}
func (f folders) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	in := strings.NewReplacer("/work", f.at(name), "/etc/ssl/certs/ca-certificates.crt", "/dev/null")
	all := []string{}
	for _, a := range args {
		all = append(all, in.Replace(a))
	}
	told = append(told, strings.Join(append(slices.Clone(args), env...), " "))
	cmd := exec.CommandContext(ctx, all[0], all[1:]...)
	cmd.Env = os.Environ()
	for _, e := range env {
		cmd.Env = append(cmd.Env, in.Replace(e))
	}
	return cmd
}
func (f folders) Stop(ctx context.Context, name string) error {
	slow, _ := time.ParseDuration(os.Getenv("TEST_STOP"))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(slow):
		return os.Remove(f.at(name) + ".awake")
	}
}
func (f folders) Start(ctx context.Context, name string) error {
	return os.WriteFile(f.at(name)+".awake", nil, 0o600)
}
func (f folders) Remove(ctx context.Context, name string) error {
	return errors.Join(os.RemoveAll(f.at(name)), os.RemoveAll(f.at(name)+".awake"))
}
func (f folders) List(context.Context) (names []string, err error) {
	all, err := os.ReadDir(f.root)
	for _, one := range all {
		if one.IsDir() {
			names = append(names, one.Name())
		}
	}
	return names, err
}
func (f folders) Awake(context.Context) (names []string, err error) {
	all, err := filepath.Glob(filepath.Join(f.root, "*.awake"))
	for _, one := range all {
		names = append(names, strings.TrimSuffix(filepath.Base(one), ".awake"))
	}
	return names, err
}

func TestMain(m *testing.M) {
	if root := os.Getenv("TEST_ROOT"); root != "" {
		box.Tools["folders"] = folders{root}
	}
	if len(os.Args) == 3 && os.Args[1] == "work" { // as in cmd/boxes
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		if err := Work(ctx, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// tool makes the stand-in, with what plays Claude Code in it.
func tool(t *testing.T, claude string) folders {
	t.Helper()
	parts, root := t.TempDir(), t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	os.WriteFile(filepath.Join(parts, "link"), []byte("#!/bin/sh\necho 'link: ready' >&2\nexec cat >/dev/null\n"), 0o700)
	os.WriteFile(filepath.Join(parts, "flume"), nil, 0o700)
	os.WriteFile(filepath.Join(root, "claude.sh"), []byte("#!/bin/bash\n"+claude), 0o600)
	was := session.Parts
	session.Parts = parts
	t.Cleanup(func() { session.Parts = was })
	t.Setenv("PARTS", parts)
	t.Setenv("TEST_ROOT", root)
	f := folders{root}
	box.Tools["folders"] = f
	return f
}

func sh(t *testing.T, dir, line string) string {
	t.Helper()
	cmd := exec.Command("sh", "-ec", line)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v %s", line, err, out)
	}
	return strings.TrimSpace(string(out))
}

// checkout is what the node prepares: origin, its clone, and the repo of the
// unit x.
func checkout(t *testing.T) (folder string) {
	folder = t.TempDir()
	folder, _ = filepath.EvalSymlinks(folder)
	sh(t, folder, `git init -q -b main work && cd work && echo a > a && git add . && git commit -qm one && git clone -q --bare . ../origin && cd .. && mkdir clones x && git clone -q origin x/repo && git init -q --bare clones/p.git &&
		cd clones/p.git && git config remote.origin.url ../../origin && git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*' && git fetch -q origin && git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main &&
		cd ../../x/repo && git checkout -q --no-track -b vessel/x`)
	return folder
}

func unitX(folder string) job {
	at := filepath.Join(folder, "x")
	return job{Job: node.Job{Folder: at, Repo: filepath.Join(at, "repo"), MayRead: []string{filepath.Join(folder, "clones", "p.git")}, Task: "task", Update: "update"}}
}

func quietSession(f folders, name string) *session.Session {
	return &session.Session{Tool: f, Name: name, Way: session.Way{Rules: []door.Rule{{Placeholder: "p"}}, Log: io.Discard}}
}

// desk is a server with one piece of work.
type desk struct {
	mu   sync.Mutex
	work []api.Work
	got  chan string
}

func (d *desk) end(what string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.work = nil
	select {
	case d.got <- what:
	default:
	}
	return nil
}
func (d *desk) Sync(_ context.Context, r api.Report) (api.Plan, error) {
	for _, e := range r.Ended {
		d.end(e.Reason)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return api.Plan{Work: slices.Clone(d.work)}, nil
}
func (d *desk) Done(context.Context, api.Run) error           { return d.end("done") }
func (d *desk) Ask(context.Context, api.Asked) error          { return d.end("asked") }
func (d *desk) HandIn(context.Context, api.HandedIn) error    { return nil }
func (d *desk) Vessels(context.Context) ([]api.Vessel, error) { return nil, nil }
func (d *desk) Propose(context.Context, output.Proposal) (string, error) {
	return "", nil
}

// spy lets a test see the job that the node gives to its runner.
type spy struct {
	node.Runner
	jobs chan node.Job
}

func (s spy) Command(j node.Job) (*exec.Cmd, error) {
	cmd, err := s.Runner.Command(j)
	s.jobs <- j
	return cmd, err
}

// begin starts the real node with one unit in the stand-in.
func begin(t *testing.T) (node.Job, func()) {
	t.Helper()
	folder := checkout(t)
	key := unit.Key{Vessel: "maintenance", Project: "shop", Instance: "i", Subject: "s"}
	d := &desk{got: make(chan string, 9), work: []api.Work{{Run: api.Run{Key: key, Run: 1}, Repo: filepath.Join(folder, "origin"), Branch: key.Branch(1), Allowance: 60, Task: "t", Update: "u"}}}
	self, _ := os.Executable()
	r := spy{Runner{Self: []string{self, "work"}, Tool: "folders", Login: "decoy"}, make(chan node.Job, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() {
		ended <- node.Run(ctx, node.Config{Server: d, Runner: r, Folder: filepath.Join(folder, "node"), Capacity: 1, Every: 50 * time.Millisecond, Silence: time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}()
	stop := sync.OnceFunc(func() { cancel(); <-ended })
	t.Cleanup(stop)
	select {
	case j := <-r.jobs:
		return j, stop
	case what := <-d.got:
		t.Fatal(what)
	case <-time.After(20 * time.Second):
		t.Fatal("no run")
	}
	return node.Job{}, nil
}

// outside stands in for the internet and writes down what is asked there.
type outside struct {
	real http.RoundTripper
	mu   sync.Mutex
	seen []string
}

func (o *outside) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Host, "127.0.0.1:") {
		return o.real.RoundTrip(r)
	}
	o.mu.Lock()
	o.seen = append(o.seen, r.Method+" "+r.URL.String())
	o.mu.Unlock()
	return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

// The node has a relay for packages at the address of its commands. It needs no
// pass and downloads any Go module.
func TestOnlyFlumeCommandsReachTheNode(t *testing.T) {
	real := http.DefaultTransport
	o := &outside{real: real}
	http.DefaultTransport = o
	t.Cleanup(func() { http.DefaultTransport = real })
	tool(t, "sleep 1\n")
	j, stop := begin(t)
	defer stop()
	way, pass, err := job{Job: j}.way(permission.Packages(nil), "secret")
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := door.NewAuthority()
	ask := func(request string) string {
		in, out := net.Pipe()
		go door.New(ca, way.Rules, way.Node, io.Discard).Serve(out)
		in.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(in, request+" HTTP/1.1\r\nHost: node.internal\r\nAuthorization: Bearer "+pass+"\r\nConnection: close\r\n\r\n")
		answer, _ := io.ReadAll(in)
		return strings.SplitN(string(answer), "\r\n", 2)[0]
	}
	for request, want := range map[string]string{
		"GET http://node.internal/go/text.attacker.example/x/@v/list":    "404",
		"GET http://node.internal/pypi/simple/x/":                        "404",
		"GET http://node.internal/x/../go/text.attacker.example/@latest": "307", // to the same path, written plainly
		"GET http://node.internal/vessels":                               "409", // it arrives, and this run may not ask
	} {
		if got := ask(request); !strings.Contains(got, want) {
			t.Errorf("%s: %s", request, got)
		}
	}
	if len(o.seen) > 0 {
		t.Errorf("the node asked %q", o.seen)
	}
}

func TestAStubbornAgentsSandboxSleepsInTime(t *testing.T) {
	t.Setenv("TEST_STOP", "5s")
	f := tool(t, `trap '' TERM; rm -f "$(dirname "$0")/../agent"; mkfifo "$(dirname "$0")/../agent"; echo begun > "$(dirname "$0")/../begun"; for i in $(seq 60); do sleep 0.5; done`)
	j, stop := begin(t)
	name := NameFor(j.Folder)
	for range 200 {
		if _, err := os.Stat(filepath.Join(f.at(name), ".door", "begun")); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	start := time.Now()
	stop()
	if awake, _ := f.Awake(t.Context()); len(awake) > 0 {
		log, _ := os.ReadFile(filepath.Join(j.Folder, "log"))
		t.Fatalf("%v is awake after %s: %s", awake, time.Since(start), log)
	}
}

// during does something while the tool lists its sandboxes.
type during struct {
	folders
	do func()
}

func (d during) List(ctx context.Context) ([]string, error) { d.do(); return d.folders.List(ctx) }

func TestSweep(t *testing.T) {
	f, mine, other := tool(t, ""), t.TempDir(), t.TempDir()
	make := func(runs, unit string, folder bool) string {
		at := filepath.Join(runs, unit)
		if folder {
			os.Mkdir(at, 0o700)
		}
		f.Create(t.Context(), NameFor(at), box.Spec{})
		return NameFor(at)
	}
	old, left, busy := make(mine, "old", false), make(mine, "left-awake", true), make(mine, "busy", true)
	theirs := make(other, "unit", false)
	held, err := lock.Take(filepath.Join(mine, "busy", "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	link := filepath.Join(t.TempDir(), "link") // another way to write the same folder
	os.Symlink(mine, link)
	var begun string
	removed, err := Sweep(t.Context(), during{f, func() {
		begun = make(mine, "begins-now", true)
		held, _ := lock.Take(filepath.Join(mine, "begins-now", "lock"))
		t.Cleanup(func() { held.Close() })
	}}, link)
	if err != nil || !slices.Equal(removed, []string{old}) {
		t.Errorf("removed %v, %v", removed, err)
	}
	awake, _ := f.Awake(t.Context())
	want := []string{busy, theirs, begun}
	slices.Sort(want)
	if slices.Sort(awake); !slices.Equal(awake, want) {
		t.Errorf("awake are %v, not %v; %s should sleep", awake, want, left)
	}
}

// cutOff starts a sandbox, but whoever asked is stopped before they hear so.
type cutOff struct{ folders }

func (c cutOff) Start(ctx context.Context, name string) error {
	c.folders.Start(ctx, name)
	return context.Canceled
}

func TestAWakeThatIsCutOffSleepsAgain(t *testing.T) {
	f := tool(t, "")
	f.Create(t.Context(), "a", box.Spec{})
	f.Stop(t.Context(), "a")
	_, err := session.Wake(t.Context(), cutOff{f}, "a", session.Way{Log: io.Discard})
	if awake, _ := f.Awake(t.Context()); err == nil || len(awake) > 0 {
		t.Fatal(err, awake)
	}
}

// Without a sandbox, an agent works in the unit's checkout and can write its
// .git. A unit can change from one way to the other.
func TestNothingFromAnOldCheckoutRunsOnTheNode(t *testing.T) {
	f, folder := tool(t, ""), checkout(t)
	f.Create(t.Context(), "a", box.Spec{})
	mark := filepath.Join(folder, "ran-on-the-node")
	sh(t, filepath.Join(folder, "x/repo"), `git config remote.origin.uploadpack 'touch "`+mark+`"; git-upload-pack'; git config core.fsmonitor 'touch "`+mark+`"'; git config remote.origin.url 'ext::touch `+mark+`'`)
	j := unitX(folder)
	p, err := j.project()
	if err != nil {
		t.Fatal(err)
	}
	p.sums(t.Context())
	if err := p.bring(t.Context(), quietSession(f, "a"), j.Folder); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("it ran")
	}
	if p.branch != "vessel/x" {
		t.Error(p.branch)
	}
	j.Folder = filepath.Join(folder, "$(id)")
	if p, err := j.project(); err == nil {
		t.Error("this is no branch:", p)
	}

}

// The sandbox was lost, but the unit's folder stayed.
func TestANewSandboxGoesOnFromWhatWasHandedIn(t *testing.T) {
	f, folder := tool(t, `echo "$@" > "$(dirname "$0")/../args"; env > "$(dirname "$0")/../env"; cat > "$(dirname "$0")/../prompt"`), checkout(t)
	sh(t, folder, `git clone -q origin other && cd other && git checkout -q -b vessel/x && echo done > work-of-run-1 && git add . && git commit -qm run-1 && git push -q origin vessel/x && cd ../clones/p.git && git fetch -q origin`)
	j := unitX(folder)
	j.Tool, j.Env = "folders", []string{"DELTA_FLUME_AGENT=http://127.0.0.1:1", "DELTA_FLUME_PASS=the-pass"}
	os.WriteFile(j.conversation(), []byte("0000-old"), 0o600)
	text, _ := json.Marshal(j)
	file := filepath.Join(j.Folder, "box.json")
	os.WriteFile(file, text, 0o600)
	t.Setenv(login, "secret")
	told = nil
	if err := Work(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	at := f.at(NameFor(j.Folder))
	read := func(name string) string {
		text, _ := os.ReadFile(filepath.Join(at, ".door", name))
		return string(text)
	}
	if args := read("args"); strings.Contains(args, "0000-old") || !strings.Contains(args, "--session-id") || strings.Contains(args, "the-pass") {
		t.Errorf("started with %s", args)
	}
	if env := read("env"); !strings.Contains(env, "DELTA_FLUME_PASS=the-pass\n") || strings.Contains(env, login) {
		t.Errorf("the environment is wrong: %s", env)
	}
	if all := strings.Join(told, "\n"); strings.Contains(all, "the-pass") || !strings.Contains(all, "claude") {
		t.Errorf("the pass is in an argument, or nothing was told: %s", all)
	}
	if prompt := read("prompt"); prompt != "task" {
		t.Errorf("the prompt is %q", prompt)
	}
	if _, err := os.Stat(filepath.Join(at, "repo", "work-of-run-1")); err != nil {
		t.Error("what run 1 has handed in is missing")
	}
}

func TestTheLogHasRoomForSoMuch(t *testing.T) {
	was := maxLog
	maxLog = 1000
	defer func() { maxLog = was }()
	for script, fits := range map[string]bool{"head -c 900 /dev/zero >&2": true, "head -c 600 /dev/zero; head -c 600 /dev/zero >&2": false, "head -c 1100 /dev/zero >&2": false} {
		f, folder := tool(t, script), t.TempDir()
		f.Create(t.Context(), "a", box.Spec{})
		os.MkdirAll(filepath.Join(f.at("a"), "repo"), 0o700)
		if err := (job{Job: node.Job{Folder: folder}}).claude(t.Context(), quietSession(f, "a"), "pass"); (err == nil) != fits {
			t.Errorf("%s: %v", script, err)
		}
	}
}

// The node waits for the lock on a unit's folder, and what a tool leaves
// running must not have it.
func TestTheLockGoesWithTheRun(t *testing.T) {
	t.Setenv("TEST_STAYS", "1")
	tool(t, "sleep 1")
	j, stop := begin(t)
	time.Sleep(500 * time.Millisecond)
	stop()
	held, err := lock.Take(filepath.Join(j.Folder, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	held.Close()
}

// wrapped is a tool that is a script around the real program, as mise and
// asdf make them.
type wrapped struct{ folders }

func (w wrapped) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	if strings.HasSuffix(args[0], "/link") {
		return exec.CommandContext(ctx, "sh", "-c", "sleep 20 & echo 'link: ready' >&2; wait")
	}
	return w.folders.Command(ctx, name, env, args...)
}

func TestSleepDoesNotWaitForAWrappedLink(t *testing.T) {
	f := tool(t, "")
	f.Create(t.Context(), "a", box.Spec{})
	s := &session.Session{Tool: wrapped{f}, Name: "a", Way: session.Way{Log: io.Discard}}
	if err := s.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := s.Sleep(t.Context()); err != nil || time.Since(start) > 3*time.Second {
		t.Fatal(err, time.Since(start))
	}
}

// dies is killed right after it has made a sandbox.
type dies struct{ folders }

func (d dies) Create(ctx context.Context, name string, s box.Spec) error {
	d.folders.Create(ctx, name, s)
	panic("killed")
}

// The sandbox is lost, and the first run that makes a new one is killed.
func TestAnOldConversationGoesWithItsSandbox(t *testing.T) {
	f, folder := tool(t, `echo "$@" > "$(dirname "$0")/../args"; cat >/dev/null`), checkout(t)
	j := unitX(folder)
	j.Tool, j.Env = "folders", []string{"DELTA_FLUME_AGENT=http://127.0.0.1:1", "DELTA_FLUME_PASS=p"}
	os.WriteFile(j.conversation(), []byte("0000-old"), 0o600) // the sandbox it was in is gone
	text, _ := json.Marshal(j)
	file := filepath.Join(j.Folder, "box.json")
	os.WriteFile(file, text, 0o600)
	box.Tools["folders"] = dies{f}
	func() { defer func() { recover() }(); Work(t.Context(), file) }()
	box.Tools["folders"] = f
	if err := Work(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(f.at(NameFor(j.Folder)), ".door", "args"))
	if strings.Contains(string(args), "0000-old") {
		t.Fatalf("a new sandbox is asked for the old conversation: %s", args)
	}
}

// Without a permission set that the project names, the agent does not start.
func TestPermissions(t *testing.T) {
	f, folder := tool(t, `cat > "$(dirname "$0")/../told"; ls "$(dirname "$0")" >> "$(dirname "$0")/../told"`), checkout(t)
	sh(t, folder, `cd work && mkdir .delta-flume && echo extra > .delta-flume/permissions && git add . && git commit -qm needs && git push -q ../origin main && git -C ../clones/p.git fetch -q origin`)
	j := unitX(folder)
	j.Tool, j.Env = "folders", []string{"DELTA_FLUME_AGENT=http://127.0.0.1:1", "DELTA_FLUME_PASS=p"}
	work := func() error {
		text, _ := json.Marshal(j)
		file := filepath.Join(j.Folder, "box.json")
		os.WriteFile(file, text, 0o600)
		return Work(t.Context(), file)
	}
	j.Permissions = filepath.Join(folder, "sets")
	if err := work(); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Fatalf("it starts without: %v", err)
	}
	if all, _ := f.List(t.Context()); len(all) > 0 {
		t.Fatalf("a sandbox was made: %s", all)
	}
	sh(t, folder, `mkdir sets && printf 'about: Use more.\ncommands: [more]\n' > sets/extra.yaml && echo > sets/more`)
	if err := work(); err != nil {
		t.Fatal(err)
	}
	told, _ := os.ReadFile(filepath.Join(f.at(NameFor(j.Folder)), ".door", "told"))
	if !strings.Contains(string(told), "task\n\nUse more.") || !strings.Contains(string(told), "\nmore\n") {
		t.Fatalf("the agent has: %s", told)
	}
}

// The node itself cleans up when it starts: after a crash, and after a unit
// whose folder is gone.
func TestTheNodeSweeps(t *testing.T) {
	f, folder := tool(t, ""), t.TempDir()
	runs := filepath.Join(folder, "runs")
	os.MkdirAll(filepath.Join(runs, "left-awake"), 0o700)
	left, old := NameFor(filepath.Join(runs, "left-awake")), NameFor(filepath.Join(runs, "old"))
	theirs := NameFor(filepath.Join(t.TempDir(), "old"))
	for _, name := range []string{left, old, theirs} {
		f.Create(t.Context(), name, box.Spec{})
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		ended <- node.Run(ctx, node.Config{Server: new(desk), Runner: Runner{Tool: "folders"}, Folder: folder, Capacity: 1, Every: 50 * time.Millisecond, Silence: time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}()
	defer func() { cancel(); <-ended }()
	want := []string{left, theirs}
	slices.Sort(want)
	for range 100 {
		all, _ := f.List(t.Context())
		awake, _ := f.Awake(t.Context())
		if slices.Sort(all); slices.Equal(all, want) && slices.Equal(awake, []string{theirs}) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	all, _ := f.List(t.Context())
	awake, _ := f.Awake(t.Context())
	t.Fatalf("there are %v, awake %v; %s should be gone and %s asleep", all, awake, old, left)
}

// silent has a link that never gets ready.
type silent struct{ folders }

func (s silent) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	if strings.HasSuffix(args[0], "/link") {
		return exec.CommandContext(ctx, "sleep", "30")
	}
	return s.folders.Command(ctx, name, env, args...)
}

func TestConnectHearsStop(t *testing.T) {
	f := tool(t, "")
	f.Create(t.Context(), "a", box.Spec{})
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(time.Second, cancel)
	start := time.Now()
	session.Wake(ctx, silent{f}, "a", session.Way{Log: io.Discard})
	if past := time.Since(start) - time.Second; past > 3*time.Second {
		t.Fatalf("it ended %s after it was stopped, which leaves no time to sleep", past.Round(time.Second))
	}
}

// shim is a script around the real program.
type shim struct{ folders }

func (s shim) Command(ctx context.Context, name string, env []string, args ...string) *exec.Cmd {
	if strings.HasSuffix(args[0], "/link") {
		return s.folders.Command(ctx, name, env, args...)
	}
	return exec.CommandContext(ctx, "sh", "-c", "sleep 30 & wait")
}

func TestBringAndSleepTogetherInTime(t *testing.T) {
	t.Setenv("TEST_STOP", "5s")
	f, folder := tool(t, ""), checkout(t)
	f.Create(t.Context(), "a", box.Spec{})
	p, err := unitX(folder).project()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var stopped time.Time
	time.AfterFunc(time.Second, func() { stopped = time.Now(); cancel() })
	s := quietSession(f, "a")
	s.Tool = shim{f}
	p.bring(ctx, s, filepath.Join(folder, "x"))
	brief, end := context.WithTimeout(context.WithoutCancel(ctx), toSleep) // as in Work
	defer end()
	s.Sleep(brief)
	if past := time.Since(stopped); past > 8*time.Second {
		t.Fatalf("it slept %s after it was stopped", past.Round(100*time.Millisecond))
	}
}

// A person's own settings for git grep change what it prints.
func TestSumsWithAPersonsGitSettings(t *testing.T) {
	folder := checkout(t)
	sh(t, folder, `cd work && mkdir sub && echo 'modernc.org/sqlite v1.0.0 h1:x=' > go.sum && cp go.sum sub/ && git add . && git commit -qm two && git push -q ../origin main && cd ../clones/p.git && git fetch -q origin`)
	p, err := unitX(folder).project()
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range []string{"", "[grep]\nlineNumber = true\n", "[color]\nui = always\n"} {
		file := filepath.Join(t.TempDir(), "config")
		os.WriteFile(file, []byte(setting), 0o600)
		t.Setenv("GIT_CONFIG_GLOBAL", file)
		ok := false
		for _, r := range permission.Packages(p.sums(t.Context())) {
			ok = ok || r.Host == "proxy.golang.org" && r.Path("/modernc.org/sqlite/@v/list") == ""
		}
		if !ok {
			t.Errorf("with %q the project's own modules are refused: %q", setting, p.sums(t.Context()))
		}
	}
}

// The node sweeps when it starts, while a unit that a crash has left awake gets
// its next run.
func TestSweepLeavesARunTimeToBegin(t *testing.T) {
	t.Setenv("TEST_STOP", "12s")
	f, folder := tool(t, "sleep 1\n"), checkout(t)
	key := unit.Key{Vessel: "maintenance", Project: "shop", Instance: "i", Subject: "s"}
	runs := filepath.Join(folder, "node", "runs")
	name := strings.ReplaceAll(strings.TrimPrefix(key.Branch(1), "vessel/"), "/", "_")
	os.MkdirAll(filepath.Join(runs, name), 0o700)
	f.Create(t.Context(), NameFor(filepath.Join(runs, name)), box.Spec{})
	go Sweep(t.Context(), f, runs)
	time.Sleep(300 * time.Millisecond)
	d := &desk{got: make(chan string, 9), work: []api.Work{{Run: api.Run{Key: key, Run: 1}, Repo: filepath.Join(folder, "origin"), Branch: key.Branch(1), Allowance: 60, Task: "t", Update: "u"}}}
	self, _ := os.Executable()
	r := spy{Runner{Self: []string{self, "work"}, Tool: "folders"}, make(chan node.Job, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		ended <- node.Run(ctx, node.Config{Server: d, Runner: r, Folder: filepath.Join(folder, "node"), Capacity: 1, Every: 50 * time.Millisecond, Silence: time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	}()
	defer func() { cancel(); <-ended }()
	start := time.Now()
	select {
	case <-r.jobs:
	case what := <-d.got:
		t.Fatalf("after %s the run ended: %s", time.Since(start).Round(time.Second), what)
	case <-time.After(20 * time.Second):
		t.Fatal("nothing")
	}
}

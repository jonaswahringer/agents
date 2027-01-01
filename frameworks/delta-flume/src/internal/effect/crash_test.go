package effect

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/procs"
)

// world is a computer with the real program: a server, a node and its sandbox.
// Only Claude Code and GitHub are stand-ins.
type world struct {
	*testing.T
	folder, bin string
	// home is the user's. A real Claude Code has its login there.
	home  string
	model string
	node  *exec.Cmd
	// seen is how much of each file has been looked through.
	seen map[string]int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := world{T: t}
	w.prepare()
	return &w
}

// prepare builds the program and starts the server, which knows one project.
func (w *world) prepare() {
	t := w.T
	t.Helper()
	if _, err := os.Stat("steps/node_modules"); err != nil {
		t.Skip("the steps program's packages are not installed; run npm ci in src/internal/effect/steps")
	}
	if _, err := exec.LookPath("bwrap"); err != nil && runtime.GOOS == "linux" {
		t.Skip("the sandbox needs bwrap on Linux")
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.folder, w.bin, w.seen = folder, filepath.Join(folder, "bin"), map[string]int{}
	if w.home == "" {
		w.home = filepath.Join(folder, "home")
	}
	w.sh("", `
mkdir -p bin home state origin.git && cp "$FROM"/testdata/* bin/
(cd "$FROM" && go build -o "$OLDPWD/bin/delta-flume" ../../cmd/delta-flume)
printf '[url "%s"]\n\tinsteadOf = https://github.com/test/tiro\n[user]\n\tname = t\n\temail = t@example.com\n' "$PWD/origin.git" > gitconfig`)
	w.sh("", `
git init -q -b main project && cd project && mkdir -p .delta-flume/vessels/maintenance
printf -- '---\nvessel: maintenance@1\nstatus: active\n---\nKeep the greeting.\n' > .delta-flume/vessels/maintenance/greetings.md
printf 'sleep 0.5\ngrep hello greeting\n' > check.sh
git add . && git commit -qm x && git clone -q --bare . ../origin.git`)
	address := freeAddress(t)
	w.start("serve", "--listen", address)
	if !until(func() bool { return w.try("delta-flume project list") == nil }) {
		t.Fatal("the server does not start")
	}
	w.sh("", `
delta-flume project add --name tiro --repo https://github.com/test/tiro
delta-flume token create --name here --kind node | delta-flume connect --with-token --server http://`+address)
}

func (w *world) env() []string {
	from, _ := os.Getwd()
	return []string{
		"PATH=" + w.bin + ":" + os.Getenv("PATH"), "FROM=" + from, "HOME=" + w.home, "USER=" + os.Getenv("USER"),
		"DELTA_FLUME_HOME=" + filepath.Join(w.folder, "state"), "GIT_CONFIG_GLOBAL=" + filepath.Join(w.folder, "gitconfig"),
		"GOCACHE=" + goEnv("GOCACHE"), "GOMODCACHE=" + goEnv("GOMODCACHE"),
	}
}

func goEnv(name string) string {
	out, _ := exec.Command("go", "env", name).Output()
	return strings.TrimSpace(string(out))
}

func (w *world) try(script string) error {
	cmd := exec.Command("sh", "-ec", script)
	cmd.Dir, cmd.Env = w.folder, w.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", script, err, out)
	}
	return nil
}

func (w *world) sh(stdin, script string) string {
	w.Helper()
	cmd := exec.Command("sh", "-ec", script)
	cmd.Dir, cmd.Env, cmd.Stdin = w.folder, w.env(), strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		w.Fatalf("%s: %v\n%s", script, err, out)
	}
	return string(out)
}

// start runs the program until the test ends, or someone kills it.
func (w *world) start(args ...string) *exec.Cmd {
	w.Helper()
	cmd := exec.Command(filepath.Join(w.bin, "delta-flume"), args...)
	cmd.Dir, cmd.Env = w.folder, w.env()
	log, err := os.OpenFile(filepath.Join(w.folder, args[0]+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		w.Fatal(err)
	}
	defer log.Close()
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		w.Fatal(err)
	}
	w.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cmd
}

func (w *world) nodeSays() string {
	text, _ := os.ReadFile(filepath.Join(w.folder, "node.log"))
	return string(text)
}

func (w *world) startNode() {
	w.Helper()
	here, _ := os.Getwd()
	w.node = w.start("node", "--steps", filepath.Join(here, "steps"), "--check", "sh check.sh", "--model", w.model)
}

// crash kills the node, and with it all that it has started, as when the power
// goes. Otherwise what it has started lives on, as when only the node dies.
func (w *world) crash(all bool) {
	w.Helper()
	w.node.Process.Signal(syscall.SIGKILL)
	w.node.Wait()
	if all {
		// What a step has started dies a moment before the steps program, which
		// must not take that for the step's result.
		run := filepath.Dir(w.log())
		if err := procs.Clear(filepath.Join(run, "repo")); err != nil {
			w.Error(err)
		}
		time.Sleep(100 * time.Millisecond)
		if err := procs.Clear(run); err != nil {
			w.Error(err)
		}
	}
	w.startNode()
}

func (w *world) log() string {
	files, _ := filepath.Glob(filepath.Join(w.folder, "state", "node", "runs", "*", "log"))
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// sees waits for something new in a file, and says so as soon as it is there.
func (w *world) sees(file func() string, what string) {
	w.Helper()
	gaveUp := false
	if !until(func() bool {
		path := file()
		text, _ := os.ReadFile(path)
		from := min(w.seen[path], len(text))
		i := strings.Index(string(text[from:]), what)
		if i >= 0 {
			w.seen[path] = from + i + len(what)
		}
		gaveUp = i < 0 && strings.Contains(string(text[from:]), `{"type":"problem"`)
		return i >= 0 || gaveUp
	}) || gaveUp {
		text, _ := os.ReadFile(file())
		w.Fatalf("there is no new %q in:\n%s\nThe node says:\n%s", what, text, w.nodeSays())
	}
}

// patience is how long to wait for something. A real agent needs more.
var patience = 15 * time.Second

func until(is func() bool) bool {
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if is() {
			return true
		}
	}
	return false
}

func freeAddress(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func (w *world) trigger(subject, message string) {
	w.Helper()
	w.sh("", fmt.Sprintf(`delta-flume trigger --key maintenance/tiro/greetings/%s --message "%s" --priority low --trigger-name test`, subject, message))
}

// gets waits until a unit has a status.
func (w *world) gets(subject, status string) {
	w.Helper()
	var all string
	if !until(func() bool {
		all = w.sh("", "delta-flume queue --all")
		return slices.ContainsFunc(strings.Split(all, "\n"), func(line string) bool {
			return strings.Contains(line, "/"+subject) && strings.Contains(line, status)
		})
	}) {
		w.Fatalf("%s is not %s:\n%s\n%s", subject, status, all, w.nodeSays())
	}
}

func step(name, state string) string {
	return fmt.Sprintf(`{"type":"step","name":%q,"state":%q}`, name, state)
}

var stepLine = regexp.MustCompile(`"type":"step","name":"([^"]+)","state":"([^"]+)"`)

// TestAUnitSurvivesCrashes sends one unit through every step, and crashes in
// front of each, in the middle of agents, and right after results are saved.
// The check finds something in round 1, and the reviewer in round 2.
func TestAUnitSurvivesCrashes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("hello", "say hello")
	trace := func() string { return filepath.Join(w.bin, "trace") }
	crashes := 0
	for _, at := range []struct {
		file func() string
		what string
	}{
		{w.log, step("write/1", "starts")}, {trace, "writer 1 commits"}, {w.log, step("write/1", "is saved")},
		{w.log, step("verify/1", "starts")}, {w.log, step("verify/1", "is saved")},
		{w.log, step("write/2", "starts")}, {trace, "writer 2 commits"},
		{w.log, step("verify/2", "starts")}, {w.log, step("verify/2", "is saved")},
		{w.log, step("review/2", "starts")}, {trace, "reviewer begins"}, {w.log, step("review/2", "is saved")},
		{w.log, step("write/3", "starts")}, {w.log, step("review/3", "starts")},
		{w.log, step("hand-in/3", "starts")}, {w.log, step("hand-in/3", "is saved")},
	} {
		w.sees(at.file, at.what)
		w.crash(crashes%2 == 0)
		crashes++
	}
	w.gets("hello", "in_review")

	text, _ := os.ReadFile(w.log())
	saved, starts := map[string]bool{}, map[string]int{}
	var order []string
	for _, line := range stepLine.FindAllStringSubmatch(string(text), -1) {
		switch name := line[1]; {
		case line[2] == "starts" && saved[name]:
			t.Errorf("%s ran again after it was saved", name)
		case line[2] == "starts":
			starts[name]++
		case !saved[name]:
			saved[name] = true
			order = append(order, name)
		}
	}
	t.Logf("%d crashes; how often each step was started: %v", crashes, starts)
	if slices.Contains(order, "done") { // the node can stop the program before that is saved
		order = order[:len(order)-1]
	}
	if want := strings.Fields("write/1 verify/1 write/2 verify/2 review/2 write/3 verify/3 review/3 hand-in/3"); !slices.Equal(order, want) {
		t.Errorf("the steps were %v, want %v", order, want)
	}
	traced, _ := os.ReadFile(trace())
	if n := strings.Count(string(traced), "answers"); n != 5 {
		t.Errorf("the agents answered %d times, want 3 changes and 2 reviews:\n%s", n, traced)
	}
	sessions := regexp.MustCompile(`(?:begins|goes on with) (\S+)`).FindAllStringSubmatch(string(traced), -1)
	for _, s := range sessions {
		if s[1] != sessions[0][1] {
			t.Errorf("the writer lost its session:\n%s", traced)
		}
	}
	gh, _ := os.ReadFile(filepath.Join(w.bin, "gh.log"))
	if strings.Count(string(gh), "create ") != 1 || !strings.Contains(string(gh), "--title Say hello") {
		t.Errorf("pull requests: %s", gh)
	}
	if got := w.sh("", "git --git-dir origin.git log --all --format=%s -1 --grep round"); got != "round 3\n" {
		t.Errorf("origin has %q", got)
	}
}

// TestOtherEnds: the writer asks a human, and a pull request that is refused
// goes back to the writer.
func TestOtherEnds(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("question", "say what you like")
	w.trigger("title", "say a wrong title")
	w.gets("question", "input_required")
	w.gets("title", "in_review")
	if gh, _ := os.ReadFile(filepath.Join(w.bin, "gh.log")); strings.Count(string(gh), "create ") != 1 || !strings.Contains(string(gh), "Say hello") {
		t.Errorf("pull requests: %s", gh)
	}
}

// TestWithClaude does it with the real Claude Code and its login, and costs a
// little: DELTA_FLUME_LIVE=haiku go test -v -run WithClaude ./src/internal/effect
func TestWithClaude(t *testing.T) {
	model := os.Getenv("DELTA_FLUME_LIVE")
	if model == "" {
		t.Skip("set DELTA_FLUME_LIVE to a model")
	}
	patience = 5 * time.Minute
	w := &world{T: t, home: os.Getenv("HOME"), model: model}
	w.prepare()
	if err := os.Remove(filepath.Join(w.bin, "claude")); err != nil {
		t.Fatal(err)
	}
	w.startNode()
	w.trigger("hello", "Add a file named greeting with one line that greets the reader and has the word hello in it.")
	w.sees(w.log, `"type":"tool_use"`) // in the middle of the first step
	w.crash(true)
	w.sees(w.log, step("review/1", "starts"))
	w.crash(true)
	w.gets("hello", "in_review")
	text, _ := os.ReadFile(w.log())
	for _, line := range stepLine.FindAllString(string(text), -1) {
		t.Log(line)
	}
	if n := strings.Count(string(text), step("write/1", "starts")); n != 2 {
		t.Errorf("the writer started %d times, want once and once after the crash", n)
	}
	body, _ := os.ReadFile(filepath.Join(w.bin, "body"))
	t.Logf("the pull request:\n%s\n%s", body, w.sh("", "git --git-dir origin.git log --all --no-merges -2 --stat"))
}

// TestOnlyTheStepsDie: the node takes that for the end of the run, as with any
// agent. A human's retry is a new run, so the steps begin again.
func TestOnlyTheStepsDie(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("hello", "say hello")
	w.sees(w.log, step("verify/1", "starts"))
	if err := procs.Clear(filepath.Dir(w.log())); err != nil {
		t.Fatal(err)
	}
	w.gets("hello", "failed")
	w.sh("", "delta-flume retry --key maintenance/tiro/greetings/hello")
	w.sees(w.log, step("write/1", "starts"))
	w.gets("hello", "in_review")
}

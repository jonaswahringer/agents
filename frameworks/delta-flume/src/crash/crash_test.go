// Package crash tries out the real program: a server, and a node that dies
// again and again. Only Claude Code and GitHub are stand-ins.
package crash

import (
	"crypto/sha256"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/procs"
	"github.com/jonaswahringer/delta-flume/src/internal/wall"
)

// world is a computer of its own, in a temporary folder and on a free port.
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
	check, err := wall.Around(nil, nil, nil).Command("/", "true", nil)
	if err == nil {
		err = check.Run()
	}
	if err != nil && os.Getenv("CI") == "" {
		t.Skipf("the project's check needs a sandbox, and there is none here: %v", err)
	} else if err != nil {
		t.Fatalf("the project's check needs a sandbox: %v", err)
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.folder, w.bin, w.seen = folder, filepath.Join(folder, "bin"), map[string]int{}
	if w.home == "" {
		w.home = filepath.Join(folder, "home")
	}
	t.Cleanup(w.removeTemps)
	w.sh(`
mkdir -p bin home state origin.git && cp "$FROM"/testdata/* bin/
(cd "$FROM" && go build -o "$OLDPWD/bin/delta-flume" ../cmd/delta-flume)
printf '[url "%s"]\n\tinsteadOf = https://github.com/test/tiro\n[user]\n\tname = t\n\temail = t@example.com\n' "$PWD/origin.git" > gitconfig`)
	// The check also tries to get at what the node has saved.
	w.sh(`
git init -q -b main project && cd project && mkdir -p .delta-flume/vessels/maintenance
printf -- '---\nvessel: maintenance@1\nstatus: active\ncheck: sh check.sh\n---\nKeep the greeting.\n' > .delta-flume/vessels/maintenance/greetings.md
printf 'if cat ../steps.json || echo x > ../steps.json; then exit 0; fi 2>/dev/null\nsleep 0.3\ngrep hello greeting\n' > check.sh
git add . && git commit -qm x && git clone -q --bare . ../origin.git`)
	address := freeAddress(t)
	w.start("serve", "--listen", address)
	if !until(func() bool { _, err := w.try("delta-flume project list"); return err == nil }) {
		t.Fatal("the server does not start")
	}
	w.sh(`
delta-flume project add --name tiro --repo https://github.com/test/tiro
delta-flume token create --name here --kind node | delta-flume connect --with-token --server http://` + address)
}

// removeTemps removes the units' folders for temporary files, which the node
// keeps in /tmp. See place.tmp.
func (w *world) removeTemps() {
	for _, run := range w.runs() {
		name := fmt.Sprintf("dfl-%x", sha256.Sum256([]byte(run)))[:14]
		if err := os.RemoveAll(filepath.Join("/tmp", name)); err != nil {
			w.Error(err)
		}
	}
}

func (w *world) env() []string {
	from, _ := os.Getwd()
	env := []string{
		"PATH=" + w.bin + ":" + os.Getenv("PATH"), "FROM=" + from, "HOME=" + w.home, "USER=" + os.Getenv("USER"),
		"DELTA_FLUME_HOME=" + filepath.Join(w.folder, "state"), "GIT_CONFIG_GLOBAL=" + filepath.Join(w.folder, "gitconfig"),
	}
	for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
		out, _ := exec.Command("go", "env", name).Output()
		env = append(env, name+"="+strings.TrimSpace(string(out)))
	}
	return env
}

func (w *world) try(script string) (string, error) {
	cmd := exec.Command("sh", "-ec", script)
	cmd.Dir, cmd.Env = w.folder, w.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w\n%s", script, err, out)
	}
	return string(out), nil
}

func (w *world) sh(script string) string {
	w.Helper()
	out, err := w.try(script)
	if err != nil {
		w.Fatal(err)
	}
	return out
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

func (w *world) startNode() {
	w.Helper()
	w.node = w.start("node", "--min-free", "0", "--model", w.model)
}

// crash kills the node, and with it all that it has started, as when the power
// goes. Otherwise what it has started lives on, as when only the node dies.
func (w *world) crash(all bool) {
	w.Helper()
	w.node.Process.Signal(syscall.SIGKILL)
	w.node.Wait()
	if all {
		w.killAgents()
	}
	w.startNode()
}

func (w *world) killAgents() {
	w.Helper()
	for _, run := range w.runs() {
		if err := procs.Clear(run); err != nil {
			w.Error(err)
		}
	}
}

// runs are the folders of the units.
func (w *world) runs() []string {
	folders, _ := filepath.Glob(filepath.Join(w.folder, "state", "node", "runs", "*"))
	return folders
}

func (w *world) nodeLog() string { return filepath.Join(w.folder, "node.log") }
func (w *world) trace() string   { return filepath.Join(w.bin, "trace") }
func (w *world) ghLog() string   { return filepath.Join(w.bin, "gh.log") }

func read(path string) string {
	text, _ := os.ReadFile(path)
	return string(text)
}

// sees waits for something new in a file, and says so as soon as it is there.
func (w *world) sees(path, what string) {
	w.Helper()
	if !until(func() bool {
		text := read(path)
		from := w.seen[path]
		i := strings.Index(text[from:], what)
		if i >= 0 {
			w.seen[path] = from + i + len(what)
		}
		return i >= 0
	}) {
		w.Fatalf("there is no new %q in %s:\n%s\nThe node says:\n%s", what, path, read(path)[w.seen[path]:], read(w.nodeLog()))
	}
}

// patience is how long to wait for something. On a busy machine a clone alone
// can take half a minute, and a real agent needs more.
var patience = 2 * time.Minute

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
	w.sh(fmt.Sprintf(`delta-flume trigger --key maintenance/tiro/greetings/%s --message "%s" --priority low --trigger-name test`, subject, message))
}

// gets waits until a unit has a status.
func (w *world) gets(subject, status string) {
	w.Helper()
	var all string
	if !until(func() bool {
		all = w.sh("delta-flume queue --all")
		return slices.ContainsFunc(strings.Split(all, "\n"), func(line string) bool {
			return strings.Contains(line, "/"+subject) && strings.Contains(line, status)
		})
	}) {
		w.Fatalf("%s is not %s:\n%s\n%s", subject, status, all, read(w.nodeLog()))
	}
}

// begins and saved are what the node says about a step.
func begins(round int, step string) string { return says("step begins", round, step) }
func saved(round int, step string) string  { return says("step is saved", round, step) }

func says(what string, round int, step string) string {
	if strings.Contains(step, " ") {
		step = `"` + step + `"`
	}
	return fmt.Sprintf("round=%d step=%s", round, step) + map[bool]string{true: " next=", false: "\n"}[what == "step is saved"]
}

var stepLine = regexp.MustCompile(`msg="step (begins|is saved)" key=\S+/(\S+) .*round=(\d+) step=("hand in"|\w+)`)

// order are the steps of a unit that were saved, and how often each began.
func (w *world) order(subject string) (saved []string, begun map[string]int) {
	w.Helper()
	begun = map[string]int{}
	for _, line := range stepLine.FindAllStringSubmatch(read(w.nodeLog()), -1) {
		switch name := strings.Trim(line[4], `"`) + "/" + line[3]; {
		case line[2] != subject:
		case line[1] == "is saved":
			saved = append(saved, name)
		case slices.Contains(saved, name):
			w.Errorf("%s ran again after it was saved", name)
		default:
			begun[name]++
		}
	}
	return saved, begun
}

// TestAUnitSurvivesCrashes sends one unit through every step, and crashes in
// front of each, in the middle of agents, and right after results are saved.
// The check finds something in round 1, and the reviewer in round 2.
func TestAUnitSurvivesCrashes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("hello", "say hello")
	log, trace := w.nodeLog(), w.trace()
	crashes := 0
	for _, at := range []struct{ file, what string }{
		{log, begins(1, "write")}, {trace, "writer 1 commits"}, {log, saved(1, "write")},
		{log, begins(1, "verify")}, {log, saved(1, "verify")},
		{log, begins(2, "write")}, {trace, "writer 2 commits"},
		{log, begins(2, "verify")}, {log, saved(2, "verify")},
		{log, begins(2, "review")}, {trace, "reviewer begins"}, {log, saved(2, "review")},
		{log, begins(3, "write")}, {log, begins(3, "review")},
		{log, begins(3, "hand in")}, {w.ghLog(), "pr create"}, {log, saved(3, "hand in")},
	} {
		w.sees(at.file, at.what)
		if reviewed := at.file == w.ghLog() || strings.Contains(at.what, "hand in"); !reviewed {
			if pushed := w.sh("git --git-dir origin.git branch --list 'vessel/*'"); pushed != "" {
				t.Errorf("%s was pushed before its review", strings.TrimSpace(pushed))
			}
		}
		w.crash(crashes%2 == 0)
		crashes++
	}
	w.gets("hello", "in_review")

	order, begun := w.order("hello")
	t.Logf("%d crashes; how often each step began: %v", crashes, begun)
	if want := strings.Split("write/1 verify/1 write/2 verify/2 review/2 write/3 verify/3 review/3 hand in/3", " "); strings.Join(order, " ") != strings.Join(want, " ") {
		t.Errorf("the steps were %v, want %v", order, want)
	}
	sessions := regexp.MustCompile(`(?:begins|goes on with) (\S+)`).FindAllStringSubmatch(read(trace), -1)
	for _, s := range sessions {
		if s[1] != sessions[0][1] {
			t.Errorf("the writer lost its session:\n%s", read(trace))
		}
	}
	if gh := read(w.ghLog()); strings.Count(gh, "pr create") != 1 || !strings.Contains(gh, "--title Say hello") {
		t.Errorf("pull requests: %s", gh)
	}
	if body := read(filepath.Join(w.bin, "body")); !strings.Contains(body, "`sh check.sh` has passed") || !strings.Contains(body, "- it is short") {
		t.Errorf("the pull request says %q", body)
	}
	if got := w.sh("git --git-dir origin.git log --branches='vessel/*' --format=%s -1"); got != "round 3\n" {
		t.Errorf("origin has %q", got)
	}
}

// TestAHumanIsAsked: by the agent, or by the node when the agent does not get
// any further.
func TestAHumanIsAsked(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("question", "ask me first")
	w.trigger("stuck", "never get it right")
	w.gets("question", "input_required")
	w.gets("stuck", "input_required")
	if order, _ := w.order("stuck"); strings.Count(strings.Join(order, " "), "verify") != 2 {
		t.Errorf("the steps were %v", order)
	}
	if gh := read(w.ghLog()); gh != "" {
		t.Errorf("pull requests: %s", gh)
	}
}

// TestOnlyAnAgentDies: the unit fails, and goes on at the same step when a human
// tries it again.
func TestOnlyAnAgentDies(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.startNode()
	w.trigger("hello", "say hello")
	for _, step := range []string{"verify", "review"} {
		w.sees(w.nodeLog(), begins(2, step))
		// On a busy machine the step begins some time before its process does, so
		// one kill can come too early.
		if !until(func() bool {
			w.killAgents()
			return strings.Contains(read(w.nodeLog())[w.seen[w.nodeLog()]:], "msg=ended")
		}) {
			t.Fatalf("the run goes on:\n%s", read(w.nodeLog()))
		}
		w.gets("hello", "failed")
		w.sh("delta-flume retry --key maintenance/tiro/greetings/hello")
	}
	w.gets("hello", "in_review")
	if _, begun := w.order("hello"); begun["verify/2"] != 2 || begun["review/2"] != 2 || begun["write/2"] != 1 {
		t.Errorf("how often each step began: %v", begun)
	}
}

// TestWithClaude does it with the real Claude Code and its login, and costs a
// little: DELTA_FLUME_LIVE=haiku go test -v -run WithClaude ./src/crash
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
	w.sees(w.nodeLog(), begins(1, "write"))
	w.sees(filepath.Join(w.runs()[0], "log"), `"type":"tool_use"`) // in the middle of it
	w.crash(true)
	w.sees(w.nodeLog(), begins(1, "review"))
	w.crash(true)
	w.gets("hello", "in_review")
	order, begun := w.order("hello")
	t.Logf("the steps were %v, and began %v", order, begun)
	t.Logf("the pull request:\n%s", read(filepath.Join(w.bin, "body")))
	t.Logf("origin has:\n%s", w.sh("git --git-dir origin.git log --branches='vessel/*' --no-merges -2 --stat"))
}

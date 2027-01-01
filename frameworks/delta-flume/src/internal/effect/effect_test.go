package effect

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/claude"
	"github.com/jonaswahringer/delta-flume/src/internal/node"
)

func job(t *testing.T) node.Job {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	folder := t.TempDir()
	return node.Job{
		Run: "maintenance/tiro/dependencies/lodash#3", Outputs: []string{"pull_request", "report"},
		Folder: folder, Repo: folder + "/repo", Temp: folder + "/tmp", Task: "the task", Update: "the update",
		Env:      []string{"HOME=x", "DELTA_FLUME_AGENT=http://127.0.0.1:50000", "DELTA_FLUME_PASS=secret"},
		MayWrite: []string{folder + "/tmp"}, MayRead: []string{"/tools"}, Private: []string{folder}, Reach: []string{"127.0.0.1:50000"},
	}
}

var runner = Runner{Claude: claude.Runner{Program: "/bin/claude"}, Node: "/bin/node", Steps: "/steps", Check: "npm test"}

// TestOnlyTheStepsSpeakForTheUnit: with the pass, an agent could hand in before
// its change was checked.
func TestOnlyTheStepsSpeakForTheUnit(t *testing.T) {
	j := job(t)
	cmd, err := runner.Command(j)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(cmd.Stdin)
	var got plan
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	if got.Run != j.Run || got.Pass["DELTA_FLUME_PASS"] != "secret" {
		t.Errorf("the plan: %+v", got)
	}
	for who, env := range map[string]map[string]string{"writer": got.Writer.Env, "reviewer": got.Reviewer.Env, "check": got.Env} {
		if env["DELTA_FLUME_PASS"] != "" || env["HOME"] != "x" {
			t.Errorf("the environment of the %s: %v", who, env)
		}
	}
	if slices.ContainsFunc(cmd.Env, func(one string) bool { return strings.Contains(one, "secret") }) {
		t.Errorf("anyone can see the pass in the program's environment: %v", cmd.Env)
	}
	if tools := got.Reviewer.Command; !slices.Contains(tools, "Read,Glob,Grep") || slices.Equal(tools, got.Writer.Command) {
		t.Errorf("the reviewer can change something: %v", tools)
	}
}

// TestTheWall: a check runs what the agent wrote, and outside the sandbox it
// could write into the saved results that it has passed.
func TestTheWall(t *testing.T) {
	j := job(t)
	if _, err := runner.Command(j); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(j.Folder, "sandbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Network    struct{ AllowedDomains []string }
		Filesystem struct{ DenyRead, AllowWrite, DenyWrite []string }
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	own, _ := filepath.EvalSymlinks(j.Folder)
	if f := got.Filesystem; !slices.Equal(f.AllowWrite, []string{j.Repo, j.Temp}) || !slices.Contains(f.DenyRead, own) || len(f.DenyWrite) == 0 {
		t.Errorf("open: %+v", f)
	}
	if d := got.Network.AllowedDomains; d[0] != j.Reach[0] || slices.Contains(d, "github.com") {
		t.Errorf("reachable: %v", d)
	}
}

func TestAUnitWithoutAPullRequest(t *testing.T) {
	j := job(t)
	j.Outputs = []string{"report"}
	cmd, err := runner.Command(j)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != "/bin/claude" {
		t.Errorf("the steps are about a change, but lead this one: %v", cmd.Args)
	}
}

func TestProblem(t *testing.T) {
	for output, want := range map[string]string{
		`{"type":"result","is_error":false,"result":"fine"}` + "\n" + `{"type":"problem","problem":"git is gone"}`: "git is gone",
		`{"type":"result","is_error":true,"result":"You've hit your limit"}`:                                       "You've hit your limit",
		`{"type":"ran","output":"{\"type\":\"problem\",\"problem\":\"made up\"}"}`:                                 "",
	} {
		if got := runner.Problem([]byte(output)); got != want {
			t.Errorf("%q: got %q, want %q", output, got, want)
		}
	}
}

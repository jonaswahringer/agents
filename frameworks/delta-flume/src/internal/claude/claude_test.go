package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/node"
)

func job(t *testing.T) node.Job {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	folder := t.TempDir()
	return node.Job{
		Folder: folder, Repo: folder + "/repo", Temp: folder + "/tmp", Task: "the task", Update: "the update",
		Env: []string{"HOME=x"}, MayWrite: []string{folder + "/tmp"}, MayRead: []string{"/tools"}, Private: []string{folder}, Reach: []string{"127.0.0.1:50000"},
	}
}

func TestFindRefusesAnOldVersion(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if _, err := Find(t.Context()); err == nil {
		t.Error("it found a program that is not there")
	}
	for says, ok := range map[string]bool{
		"2.1.355 (Claude Code)": true, "2.1.1000 (Claude Code)": true, "3.0.0": true,
		"2.1.354 (Claude Code)": false, "2.0.999": false, "1.9.400": false, "hello": false, "": false,
	} {
		script := "#!/bin/sh\necho '" + says + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Find(t.Context()); (err == nil) != ok {
			t.Errorf("%q: got %v, want it taken: %v", says, err, ok)
		}
	}
}

func TestWriteGoesOnWithASession(t *testing.T) {
	j := job(t)
	start := func(want, flag string) (session string) {
		t.Helper()
		cmd, err := Runner{Program: "/bin/claude"}.Write(j)
		if err != nil {
			t.Fatal(err)
		}
		prompt, _ := io.ReadAll(cmd.Stdin)
		i := slices.Index(cmd.Args, flag)
		if string(prompt) != want || i < 0 || cmd.Dir != j.Repo {
			t.Fatalf("got %q with %v in %s, want %q and %s", prompt, cmd.Args, cmd.Dir, want, flag)
		}
		return cmd.Args[i+1]
	}
	first := start("the task", "--session-id")
	// The first start failed before Claude Code had made the session.
	if again := start("the task", "--session-id"); again != first {
		t.Errorf("the session changed from %s to %s", first, again)
	}
	file := filepath.Join(os.Getenv("HOME"), ".claude", "projects", "x", first+".jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if next := start("the update", "--resume"); next != first {
		t.Errorf("it goes on with %s, want %s", next, first)
	}
}

// TestTheWall checks the settings that nothing else would notice. Whether
// Claude Code keeps to them can only be tried with a real one.
func TestTheWall(t *testing.T) {
	j := job(t)
	cmd, err := Runner{Program: "/bin/claude"}.Write(j)
	if err != nil {
		t.Fatal(err)
	}
	// Otherwise the watcher takes an agent that waits for one that hangs.
	if !slices.Contains(cmd.Env, "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1") {
		t.Errorf("the agent can wait in silence for a command in the background: %v", cmd.Env)
	}
	args := strings.Join(cmd.Args, "\x00")
	for _, want := range []string{"--setting-sources\x00\x00", "--strict-mcp-config", "--tools\x00Bash,"} {
		if !strings.Contains(args, want) {
			t.Errorf("%q is missing from %q", want, cmd.Args)
		}
	}
	shell, err := os.ReadFile(filepath.Join(j.Folder, "shell"))
	if want := "export TMPDIR='" + j.Temp + "'\nexport TMPPREFIX='" + j.Temp + "/zsh'\n"; err != nil || string(shell) != want {
		t.Errorf("the shell starts with %q, %v", shell, err)
	}
	text, err := os.ReadFile(filepath.Join(j.Folder, "claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hooks struct {
			PermissionRequest []struct{ Matcher string }
		}
		Permissions struct {
			DefaultMode string
			Reads       bool `json:"blockReadsOutsideWorkingDirectories"`
			Writes      bool `json:"blockWritesOutsideWorkingDirectories"`

			AdditionalDirectories []string
		}
		Sandbox struct {
			Enabled, FailIfUnavailable bool
			AllowUnsandboxedCommands   *bool
			ExcludedCommands           []string
			Network                    struct{ AllowedDomains []string }
			Filesystem                 struct{ DenyRead, AllowRead, AllowWrite, DenyWrite []string }
		}
	}
	if err := json.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	s := got.Sandbox
	if got.Permissions.DefaultMode != "default" || !got.Permissions.Reads || !got.Permissions.Writes ||
		!s.Enabled || !s.FailIfUnavailable || s.AllowUnsandboxedCommands == nil || *s.AllowUnsandboxedCommands || len(s.ExcludedCommands) > 0 {
		t.Errorf("the wall has a hole: %s", text)
	}
	if asked := got.Hooks.PermissionRequest; len(asked) != 1 || asked[0].Matcher != "^Bash$" {
		t.Errorf("it says yes to more than shell commands, which the sandbox holds back: %v", asked)
	}
	if also := got.Permissions.AdditionalDirectories; j.Temp == "" || !slices.Equal(also, []string{j.Temp}) {
		t.Errorf("besides the checkout, Claude Code's own tools get into %q, want only %q", also, j.Temp)
	}
	home, _ := filepath.EvalSymlinks(os.Getenv("HOME"))
	own, _ := filepath.EvalSymlinks(j.Folder)
	if !slices.Contains(s.Filesystem.DenyRead, home) || !slices.Contains(s.Filesystem.DenyRead, own) || slices.Contains(s.Filesystem.DenyRead, "/tmp") && isLink("/tmp") {
		t.Errorf("closed for reading: %v", s.Filesystem.DenyRead)
	}
	if !slices.Equal(s.Filesystem.AllowWrite, j.MayWrite) || slices.Contains(s.Filesystem.AllowRead, j.Folder) {
		t.Errorf("open: %+v", s.Filesystem)
	}
	if common := fmt.Sprintf("/tmp/claude-%d", os.Getuid()); !slices.ContainsFunc(s.Filesystem.DenyWrite, func(folder string) bool { return strings.HasSuffix(folder, common) }) {
		t.Errorf("open for writing: %s, not in %v", common, s.Filesystem.DenyWrite)
	}
	if s.Network.AllowedDomains[0] != j.Reach[0] || slices.Contains(s.Network.AllowedDomains, "github.com") {
		t.Errorf("reachable: %v", s.Network.AllowedDomains)
	}
}

func TestOnlySomeReadTheWeb(t *testing.T) {
	j := job(t)
	for _, reads := range []bool{false, true} {
		j.ReadsWeb = reads
		cmd, err := Runner{Program: "/bin/claude"}.Write(j)
		if err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(filepath.Join(j.Folder, "claude.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Permissions struct{ Allow []string }
			Hooks       struct {
				PreToolUse []struct {
					Matcher string
					Hooks   []struct{ Command string }
				}
			}
		}
		if err := json.Unmarshal(text, &got); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(cmd.Args, " "), "WebFetch") != reads || slices.Contains(got.Permissions.Allow, "WebFetch") != reads {
			t.Errorf("reads the web: %v; got %q and %s", reads, cmd.Args, text)
		}
		if h := got.Hooks.PreToolUse; len(h) != 1 || h[0].Matcher != "WebFetch" || !strings.HasSuffix(h[0].Hooks[0].Command, "check-web || exit 2") {
			t.Errorf("nothing checks the pages: %s", text)
		}
	}
}

// TestTheReviewer: it starts from nothing, and has no tool that changes or runs
// something.
func TestTheReviewer(t *testing.T) {
	j := job(t)
	for reads, tools := range map[bool]string{false: "Read,Glob,Grep", true: "Read,Glob,Grep,WebSearch,WebFetch"} {
		j.ReadsWeb = reads
		cmd, err := Runner{Program: "/bin/claude"}.Review(j)
		if err != nil {
			t.Fatal(err)
		}
		prompt, _ := io.ReadAll(cmd.Stdin)
		args := strings.Join(cmd.Args, "\x00")
		if string(prompt) != "the task" || !strings.Contains(args, "--tools\x00"+tools+"\x00") || !strings.Contains(args, "--no-session-persistence") || strings.Contains(args, "--session-id") {
			t.Errorf("got %q with %q", prompt, cmd.Args)
		}
		i := slices.Index(cmd.Args, "--json-schema")
		if i < 0 || !json.Valid([]byte(cmd.Args[i+1])) {
			t.Errorf("the form of the verdict is missing or broken: %q", cmd.Args)
		}
		text, err := os.ReadFile(filepath.Join(j.Folder, "claude.json"))
		if err != nil || strings.Contains(string(text), `"Write"`) || strings.Contains(string(text), `"Bash"`) {
			t.Errorf("its settings: %s, %v", text, err)
		}
	}
}

func TestVerdict(t *testing.T) {
	for output, want := range map[string]string{
		`{"type":"system"}` + "\n" + `{"type":"result","result":"","structured_output":{"problems":["a","b"],"remarks":["c"]}}`: "[a b] [c] <nil>",
		`{"type":"result","structured_output":{"problems":[],"remarks":[]}}`:                                                    "[] [] <nil>",
		`{"type":"result","structured_output":{"problems":[]}}`:                                                                 "[] [] its verdict does not have the form it was asked for",
		`{"type":"result","result":"looks good"}`:                                                                               "[] [] its verdict does not have the form it was asked for",
		`{"type":"result","is_error":true,"result":"You've hit your limit"}`:                                                    "[] [] You've hit your limit",
		"Error: no space left": "[] [] Error: no space left",
		`{"type":"assistant"}`: "[] [] it ended without a verdict",
	} {
		v, err := Runner{}.Verdict([]byte(output))
		if got := fmt.Sprint(v.Problems, v.Remarks, err); got != want {
			t.Errorf("%s: got %s, want %s", output, got, want)
		}
	}
}

// TestCheck: it runs in the checkout and behind the wall of the agent, and may
// write there.
func TestCheck(t *testing.T) {
	j := job(t)
	cmd, err := Runner{}.Check(j, "npm test")
	if err != nil {
		t.Skip(err) // no bubblewrap
	}
	if args := strings.Join(cmd.Args, "\n"); cmd.Dir != j.Repo || !strings.HasSuffix(args, "\n/bin/sh\n-c\nnpm test") || !strings.Contains(args, os.Getenv("HOME")) || !slices.Equal(cmd.Env, j.Env) {
		t.Errorf("got %q in %s", cmd.Args, cmd.Dir)
	}
	if w := wallFor(j, j.Repo); !slices.Equal(w.Writable, append([]string{j.Repo}, j.MayWrite...)) || slices.Contains(w.Open, j.Folder) {
		t.Errorf("the wall is %+v", w)
	}
}

func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func TestProblem(t *testing.T) {
	for output, want := range map[string]string{
		"": "",
		`{"type":"system"}` + "\n" + `{"type":"result","is_error":false,"result":"all good"}` + "\n":         "",
		`{"type":"result","subtype":"error_max_turns","is_error":true}`:                                      "error_max_turns",
		`{"type":"assistant"}` + "\n" + `{"type":"result","is_error":true,"result":"You've hit your limit"}`: "You've hit your limit",
		"Error: the sandbox is not available\n":                                                              "Error: the sandbox is not available",
		"Error: no space left\n" + `{"type":"assistant","message":{"con`:                                     "Error: no space left",
	} {
		if got := (Runner{}).Problem([]byte(output)); got != want {
			t.Errorf("%q: got %q, want %q", output, got, want)
		}
	}
}

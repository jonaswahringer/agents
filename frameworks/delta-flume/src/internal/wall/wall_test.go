package wall

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// behind is a home folder with something private in it, and a checkout that a
// command works in.
type behind struct {
	*testing.T
	home, repo string
	wall       Wall
}

func newBehind(t *testing.T) behind {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := behind{T: t, home: filepath.Join(folder, "home"), repo: filepath.Join(folder, "home", "runs", "repo")}
	t.Setenv("HOME", b.home)
	tools := filepath.Join(b.home, "tools")
	if err := errors.Join(os.MkdirAll(b.repo, 0o700), os.Mkdir(tools, 0o700),
		os.WriteFile(filepath.Join(b.home, "login"), []byte("SECRET"), 0o600),
		os.WriteFile(filepath.Join(tools, "tool"), []byte("a tool"), 0o600)); err != nil {
		t.Fatal(err)
	}
	b.wall = Around([]string{b.repo, tools}, []string{b.repo}, nil)
	if out, err := b.run("true"); err != nil && os.Getenv("CI") == "" {
		t.Skipf("there is no sandbox here, such as inside another one: %v, %s", err, out)
	} else if err != nil {
		t.Fatalf("the sandbox does not work: %v, %s", err, out)
	}
	return b
}

func (b behind) run(script string) (string, error) {
	b.Helper()
	cmd, err := b.wall.Command(b.repo, script, os.Environ())
	if err != nil {
		return "", err
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestWhatACommandCanDo(t *testing.T) {
	b := newBehind(t)
	for script, want := range map[string]string{
		`echo mine > file && cat file`:  "mine",
		`cat ../../tools/tool`:          "a tool",
		`exit 3`:                        "exit status 3",
		`(sleep 0.1; echo late) & wait`: "late",
	} {
		got, err := b.run(script)
		if err != nil {
			got = strings.TrimSpace(got + " " + err.Error())
		}
		if !strings.HasSuffix(got, want) {
			t.Errorf("%s: got %q, want %q", script, got, want)
		}
	}
}

func TestWhatACommandCannotDo(t *testing.T) {
	b := newBehind(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	outside := filepath.Join(b.home, "outside")
	for name, script := range map[string]string{
		"read a login":                 `cat '` + b.home + `/login'`,
		"list the home folder":         `ls '` + b.home + `' | grep login`,
		"write next to its folder":     `echo x > '` + outside + `'`,
		"change a tool":                `echo x > ../../tools/tool`,
		"reach a service here":         `exec 3<>/dev/tcp/127.0.0.1/` + port,
		"start a program from outside": `launchctl submit -l dfl-wall-test -- /usr/bin/touch '` + outside + `' || systemd-run --user touch '` + outside + `'`,
		"open a file with another app": `open -g '` + b.home + `/tools'`,
		"ask another app":              `osascript -e 'tell application "Finder" to get name of home'`,
	} {
		if strings.Contains(script, "/dev/tcp") {
			script = "bash -c '" + script + "'"
		}
		if out, err := b.run(script); err == nil {
			t.Errorf("it can %s: %q", name, out)
		}
	}
	exec.Command("launchctl", "remove", "dfl-wall-test").Run()
	if _, err := os.Stat(outside); err == nil {
		t.Error("it wrote outside its folder")
	}
	if text, _ := os.ReadFile(filepath.Join(b.home, "tools", "tool")); string(text) != "a tool" {
		t.Errorf("the tool is now %q", text)
	}
}

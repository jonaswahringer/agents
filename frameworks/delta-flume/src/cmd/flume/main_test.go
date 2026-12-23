package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newHome sets up a folder for flume with one project, tiro, that has one
// instance. The path is short, because a socket's path must be.
func newHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "flume")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	script := `
set -e
git init -q -b main origin && cd origin
mkdir -p .delta-flume/vessels/maintenance && echo x > .delta-flume/vessels/maintenance/dependencies.md
git add . && git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qm x
git clone -q . ../tiro`
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	config := fmt.Sprintf(`{"projects": {"tiro": %q}}`, filepath.Join(dir, "tiro"))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLUME_HOME", dir)
	return dir
}

// start runs the server until stop is called, and waits until it answers.
func start(t *testing.T, dir string) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"serve"}, io.Discard, io.Discard) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if conn, err := net.Dial("unix", filepath.Join(dir, "flume.sock")); err == nil {
			conn.Close()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the server ended: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the server does not answer")
		}
	}
	return func() {
		t.Helper()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the server stopped with %v", err)
		}
	}
}

func submitArgs(message string) []string {
	return []string{"submit", "--key", "maintenance/tiro/dependencies/lodash", "--message", message, "--priority", "low", "--trigger-name", "manual"}
}

func TestSubmitToAServer(t *testing.T) {
	dir := newHome(t)
	want := func(args []string, out, says string) {
		t.Helper()
		var stdout bytes.Buffer
		err := run(t.Context(), args, &stdout, io.Discard)
		if stdout.String() != out || (err == nil) != (says == "") || (err != nil && !strings.Contains(err.Error(), says)) {
			t.Errorf("%v: printed %q and returned %v, want %q and %q", args, stdout.String(), err, out, says)
		}
	}

	want(submitArgs("one"), "", "no flume server on "+dir)
	stop := start(t, dir)
	want(submitArgs("one"), "queued maintenance/tiro/dependencies/lodash\n", "")
	want([]string{"serve"}, "", "already running")
	info, err := os.Stat(filepath.Join(dir, "flume.sock"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("only the owner may use the socket: %v, %v", info.Mode(), err)
	}
	stop()

	// A server that crashed leaves its socket behind.
	left, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "flume.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	left.SetUnlinkOnClose(false)
	left.Close()
	want(submitArgs("one"), "", "no flume server on "+dir)
	stop = start(t, dir)
	want(submitArgs("one"), "dropped maintenance/tiro/dependencies/lodash\n", "")
	want(submitArgs("two"), "updated maintenance/tiro/dependencies/lodash\n", "")
	unknown := submitArgs("one")
	unknown[2] = "maintenance/tiro/docs/README.md"
	want(unknown, "", "unknown vessel instance maintenance/docs")
	stop()
}

func TestWrongUsage(t *testing.T) {
	t.Setenv("FLUME_HOME", t.TempDir())
	for _, tc := range []struct {
		args []string
		says string
	}{
		{nil, "flume serve"},
		{[]string{"trigger"}, `no command "trigger"`},
		{[]string{"submit"}, "--key, --message, --priority, --trigger-name missing"},
		{[]string{"submit", "lodash"}, `"lodash" has no flag in front of it`},
		{[]string{"submit", "--key", "lodash"}, "want <vessel>/<project>/<instance>/<subject>"},
		{[]string{"submit", "--priority", "urgent"}, "want low, normal, high or critical"},
	} {
		var stderr bytes.Buffer
		if err := run(t.Context(), tc.args, io.Discard, &stderr); !errors.Is(err, errUsage) || !strings.Contains(stderr.String(), tc.says) {
			t.Errorf("%q: got %v and %q, want %q", tc.args, err, stderr.String(), tc.says)
		}
	}
}

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FLUME_HOME", dir)
	serve := func() error { return run(t.Context(), []string{"serve"}, io.Discard, io.Discard) }
	if err := serve(); err == nil || !strings.Contains(err.Error(), "config.json is missing") {
		t.Errorf("no config: %v", err)
	}
	for text, says := range map[string]string{
		`{"project": {}}`:                        "unknown field",
		`{"projects": {"tiro": "tiro"}}`:         "must be a full path",
		`{"projects": {"tiro": "/no/such/one"}}`: "is not a git clone",
	} {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := serve(); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: got %v, want %q", text, err, says)
		}
	}
}

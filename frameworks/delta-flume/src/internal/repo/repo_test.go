package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestTimeLimit(t *testing.T) {
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "x.git")
	run(t, origin, "init", "-q", "-b", "main")
	run(t, origin, "commit", "-q", "--allow-empty", "-m", "x")
	if err := New(origin, clone).Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	run(t, clone, "config", "remote.origin.uploadpack", "exec sleep 5;")
	start := time.Now()
	if err := update(t.Context(), clone, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("got %v", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("a limit of 0.3 s took %s", took)
	}
}

// TestHand plays an agent's checkout, the clone in between, and an origin
// that others push to as well.
func TestHand(t *testing.T) {
	origin, folder := t.TempDir(), t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	run(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	clone := New(origin, filepath.Join(folder, "clone.git"))
	if err := clone.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	agent, human := filepath.Join(folder, "agent"), filepath.Join(folder, "human")
	run(t, folder, "clone", "-q", origin, agent)
	run(t, folder, "clone", "-q", origin, human)
	run(t, agent, "checkout", "-qb", "mine")
	run(t, agent, "branch", "other")
	hand := func(want error, onOrigin string) {
		t.Helper()
		if _, err := clone.Hand(t.Context(), agent, "mine"); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
		out, _ := exec.Command("git", "-C", origin, "log", "--format=%s", "mine").Output()
		if got := strings.Join(strings.Fields(string(out)), " "); !strings.HasPrefix(got, onOrigin) {
			t.Errorf("origin has %q, want %q", got, onOrigin)
		}
	}
	commit := func(where, what string) { run(t, where, "commit", "-q", "--allow-empty", "-m", what) }

	hand(ErrNothingNew, "")
	commit(agent, "one")
	hand(nil, "one first")
	hand(nil, "one first") // the same again
	run(t, agent, "commit", "-q", "--amend", "--allow-empty", "-m", "better")
	hand(nil, "better first")

	run(t, human, "fetch", "-q")
	run(t, human, "checkout", "-q", "mine")
	commit(human, "human")
	run(t, human, "push", "-q", "origin", "mine")
	commit(agent, "two")
	hand(ErrOthers, "human better first")
	run(t, agent, "fetch", "-q", "origin")
	run(t, agent, "rebase", "-q", "origin/mine")
	hand(nil, "two human better first")
	if out, _ := exec.Command("git", "-C", origin, "branch", "--format=%(refname:short)").Output(); string(out) != "main\nmine\n" {
		t.Errorf("origin has the branches %q", out)
	}
}

// TestHandDoesNotTrustTheCheckout: an agent can leave anything in .git.
func TestHandDoesNotTrustTheCheckout(t *testing.T) {
	origin, folder := t.TempDir(), t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	run(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	clone := New(origin, filepath.Join(folder, "clone.git"))
	if err := clone.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(folder, "ran")
	command := "touch '" + ran + "'; false"
	checkout := func(name string) string {
		agent := filepath.Join(folder, name)
		run(t, folder, "clone", "-q", origin, agent)
		run(t, agent, "checkout", "-qb", "mine")
		run(t, agent, "commit", "-q", "--allow-empty", "-m", "one")
		return agent
	}

	evil := checkout("evil")
	for _, name := range []string{"core.fsmonitor", "core.sshCommand", "uploadpack.packObjectsHook", "core.pager", "core.alternateRefsCommand", "credential.helper"} {
		run(t, evil, "config", name, command)
	}
	for _, hook := range []string{"pre-push", "post-update", "reference-transaction", "pre-receive"} {
		if err := os.WriteFile(filepath.Join(evil, ".git", "hooks", hook), []byte("#!/bin/sh\n"+command), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := clone.Hand(t.Context(), evil, "mine"); err != nil {
		t.Errorf("handing in: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command from the checkout ran")
	}

	link := filepath.Join(folder, "link")
	if err := errors.Join(os.Mkdir(link, 0o755), os.Symlink(filepath.Join(evil, ".git"), filepath.Join(link, ".git"))); err != nil {
		t.Fatal(err)
	}
	borrows := checkout("borrows")
	if err := os.WriteFile(filepath.Join(borrows, ".git/objects/info/alternates"), []byte(evil+"/.git/objects"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{link, borrows} {
		if _, err := clone.Hand(t.Context(), agent, "mine"); err == nil {
			t.Errorf("%s: the commits of another repository were taken", agent)
		}
	}
}

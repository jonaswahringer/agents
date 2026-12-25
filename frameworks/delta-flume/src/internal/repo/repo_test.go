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

// hands is an agent's checkout, the clone in between, and an origin that
// others push to as well.
type hands struct {
	*testing.T
	clone                 *Clone
	origin, folder, agent string
}

func newHands(t *testing.T) hands {
	h := hands{T: t, origin: t.TempDir(), folder: t.TempDir()}
	run(t, h.origin, "init", "-q", "-b", "main")
	run(t, h.origin, "commit", "-q", "--allow-empty", "-m", "first")
	h.clone = New(h.origin, filepath.Join(h.folder, "clone.git"))
	if err := h.clone.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.agent = h.checkout("agent")
	return h
}

func (h hands) checkout(name string) string {
	folder := filepath.Join(h.folder, name)
	run(h.T, h.folder, "clone", "-q", h.origin, folder)
	run(h.T, folder, "checkout", "-qb", "mine")
	return folder
}

// commit makes one that changes a file, or none.
func (h hands) commit(where, message string, files ...string) {
	for _, name := range files {
		path := filepath.Join(where, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(message), 0o644)); err != nil {
			h.Fatal(err)
		}
		run(h.T, where, "add", name)
	}
	run(h.T, where, "commit", "-q", "--allow-empty", "-m", message)
}

func (h hands) in(guarded ...string) error {
	pack, err := Pack(h.Context(), h.agent)
	if err != nil {
		return err
	}
	return h.clone.Hand(h.Context(), pack, "mine", guarded)
}

func (h hands) onOrigin(want string) {
	h.Helper()
	out, _ := exec.Command("git", "-C", h.origin, "log", "--topo-order", "--format=%s", "mine").Output()
	if got := strings.Join(strings.Fields(string(out)), " "); got != want {
		h.Errorf("origin has %q, want %q", got, want)
	}
}

func TestHand(t *testing.T) {
	h := newHands(t)
	hand := func(want error, onOrigin string) {
		t.Helper()
		if err := h.in(); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
		h.onOrigin(onOrigin)
	}
	human := h.checkout("human")
	run(t, h.agent, "branch", "other")

	hand(ErrNothingNew, "")
	h.commit(h.agent, "one")
	hand(nil, "one first")
	hand(nil, "one first") // the same again
	run(t, h.agent, "commit", "-q", "--amend", "--allow-empty", "-m", "better")
	hand(nil, "better first")

	run(t, human, "fetch", "-q")
	run(t, human, "reset", "-q", "--hard", "origin/mine")
	h.commit(human, "human")
	run(t, human, "push", "-q", "origin", "mine")
	h.commit(h.agent, "two")
	hand(ErrOthers, "human better first")
	run(t, h.agent, "fetch", "-q", "origin")
	run(t, h.agent, "rebase", "-q", "origin/mine")
	hand(nil, "two human better first")
	// It stays theirs after the agent has handed in on top of it.
	run(t, h.agent, "reset", "-q", "--hard", "HEAD~2")
	h.commit(h.agent, "three")
	hand(ErrOthers, "two human better first")
	run(t, h.agent, "reset", "-q", "--hard", "origin/mine")
	h.commit(h.agent, "four")
	hand(nil, "four human better first")

	if out, _ := exec.Command("git", "-C", h.origin, "branch", "--format=%(refname:short)").Output(); string(out) != "main\nmine\n" {
		t.Errorf("origin has the branches %q", out)
	}
	run(t, h.agent, "checkout", "-q", "--detach")
	hand(errDetached, "four human better first")
}

func TestHandGuardsFolders(t *testing.T) {
	h := newHands(t)
	h.commit(h.agent, "one", "src/a", "docs/.github/x")
	if err := h.in(".github", ".ci.yml"); err != nil {
		t.Errorf("nothing guarded has changed: %v", err)
	}
	for _, name := range []string{".github/workflows/x.yml", ".ci.yml"} {
		h.commit(h.agent, "two", name)
		if err := h.in(".github", ".ci.yml"); !errors.Is(err, ErrGuarded) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: got %v", name, err)
		}
		run(t, h.agent, "reset", "-q", "--hard", "HEAD~1")
	}
	h.onOrigin("one first")

	// What others have changed there is not the agent's.
	h.commit(h.origin, "ci", ".github/workflows/x.yml")
	run(t, h.agent, "fetch", "-q")
	run(t, h.agent, "merge", "-q", "-m", "merge", "origin/main")
	if err := h.in(".github"); err != nil {
		t.Errorf("a change from the default branch: %v", err)
	}
	run(t, h.agent, "rm", "-q", ".github/workflows/x.yml")
	h.commit(h.agent, "remove")
	if err := h.in(".github"); !errors.Is(err, ErrGuarded) {
		t.Errorf("a removed workflow: %v", err)
	}
	if err := h.in(); err != nil {
		t.Errorf("it is allowed: %v", err)
	}
}

// TestHandDoesNotTrustThePack: an agent can hand in any bytes.
func TestHandDoesNotTrustThePack(t *testing.T) {
	h := newHands(t)
	h.commit(h.agent, "one")
	good, err := Pack(t.Context(), h.agent)
	if err != nil {
		t.Fatal(err)
	}
	run(t, h.agent, "checkout", "-qb", "main2")
	other, err := Pack(t.Context(), h.agent)
	if err != nil {
		t.Fatal(err)
	}
	// A repository of the user's that the agent cannot read, but knows of.
	private := filepath.Join(h.folder, "private")
	run(t, h.folder, "init", "-q", "-b", "mine", private)
	h.commit(private, "secret")
	secret, _ := exec.Command("git", "-C", private, "rev-parse", "HEAD").Output()
	borrowed := []byte("# v2 git bundle\n-" + strings.TrimSpace(string(secret)) + " \n" + strings.TrimSpace(string(secret)) + " refs/heads/mine\n\n")
	for name, pack := range map[string][]byte{
		"nothing": nil, "no pack": []byte("gitdir: " + private), "cut off": good[:len(good)-30], "another branch": other, "commits it does not have": borrowed,
	} {
		if err := h.clone.Hand(t.Context(), pack, "mine", nil); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
	h.onOrigin("")
	if left, _ := filepath.Glob(filepath.Join(h.clone.Folder, "taken-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

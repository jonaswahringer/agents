package repo

import (
	"bytes"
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

// TestHelpersStop: git's helpers do not go on after it was stopped.
func TestHelpersStop(t *testing.T) {
	folder := t.TempDir()
	run(t, folder, "init", "-q")
	mark := filepath.Join(folder, "mark")
	run(t, folder, "config", "alias.wait", "!(sleep 1; touch '"+mark+"') & sleep 5")
	if _, err := Git(t.Context(), folder, 200*time.Millisecond, "wait"); err == nil {
		t.Error("it did not stop")
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(mark); err == nil {
		t.Error("a helper went on")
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
	commit, err := h.clone.Take(h.Context(), pack, "mine", guarded)
	if err != nil {
		return err
	}
	return h.clone.Push(h.Context(), "mine", commit, guarded)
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
	// The node was cut off right after a push, and has not seen it arrive.
	run(t, h.clone.Folder, "update-ref", "-d", "refs/remotes/origin/mine")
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

// TestPushComesLater: time passes between the two, and a lot can happen.
func TestPushComesLater(t *testing.T) {
	h := newHands(t)
	human := h.checkout("human")
	take := func() (commit string) {
		t.Helper()
		pack, err := Pack(t.Context(), h.agent)
		if err == nil {
			commit, err = h.clone.Take(t.Context(), pack, "mine", []string{".github"})
		}
		if err != nil {
			t.Fatal(err)
		}
		return commit
	}
	push := func(commit string) error { return h.clone.Push(t.Context(), "mine", commit, []string{".github"}) }

	h.commit(h.agent, "one")
	one := take()
	h.onOrigin("")
	h.commit(h.agent, "two")
	two := take()
	if err := push(one); err != nil {
		t.Errorf("an earlier commit: %v", err)
	}
	h.onOrigin("one first")

	h.commit(h.origin, "ci", ".github/workflows/x.yml")
	if err := push(two); !errors.Is(err, ErrGuarded) {
		t.Errorf("the default branch has another workflow now: %v", err)
	}
	run(t, h.agent, "fetch", "-q")
	run(t, h.agent, "merge", "-q", "-m", "merge", "origin/main")
	merged := take()
	h.commit(human, "human")
	run(t, human, "push", "-qf", "origin", "mine")
	if err := push(merged); !errors.Is(err, ErrOthers) {
		t.Errorf("someone else has pushed meanwhile: %v", err)
	}
	h.onOrigin("human first")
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

	// The default branch no longer has a workflow, and an old commit does.
	h.commit(h.origin, "old", ".github/workflows/old.yml")
	run(t, h.agent, "fetch", "-q")
	run(t, h.agent, "reset", "-q", "--hard", "origin/main")
	h.commit(h.agent, "from an old start")
	run(t, h.origin, "rm", "-q", ".github/workflows/old.yml")
	h.commit(h.origin, "gone")
	if err := h.in(".github"); !errors.Is(err, ErrGuarded) {
		t.Errorf("a workflow from an old commit: %v", err)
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
	// What git does with a link to a repository is up to that repository.
	linked := filepath.Join(h.folder, "linked")
	decoy := filepath.Join(h.folder, "decoy")
	if err := os.WriteFile(decoy, []byte("oauth_token: DECOY"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, h.folder, "clone", "-q", h.agent, linked)
	run(t, linked, "checkout", "-q", "-B", "mine", "origin/mine")
	if err := os.Symlink(decoy, filepath.Join(linked, ".git", "shallow")); err != nil {
		t.Fatal(err)
	}
	link := []byte("gitdir: " + linked + "/.git\n")
	if _, err := h.clone.Take(t.Context(), link, "mine", nil); err == nil || strings.Contains(err.Error(), "DECOY") {
		t.Errorf("a link: %v", err)
	}
	// A repository of the user's that the agent cannot read, but knows of.
	private := filepath.Join(h.folder, "private")
	run(t, h.folder, "init", "-q", "-b", "mine", private)
	h.commit(private, "secret")
	secret, _ := exec.Command("git", "-C", private, "rev-parse", "HEAD").Output()
	borrowed := []byte("# v2 git bundle\n-" + strings.TrimSpace(string(secret)) + " \n" + strings.TrimSpace(string(secret)) + " refs/heads/mine\n\n")
	for name, pack := range map[string][]byte{
		"nothing": nil, "a link to a private one": []byte("gitdir: " + private + "/.git\n"), "a newer kind": bytes.Replace(good, []byte("v2"), []byte("v3"), 1), "cut off": good[:len(good)-30], "another branch": other, "commits it does not have": borrowed,
	} {
		if _, err := h.clone.Take(t.Context(), pack, "mine", nil); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
	h.onOrigin("")
	if left, _ := filepath.Glob(filepath.Join(h.clone.Folder, "taken-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

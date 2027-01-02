package repo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDiffersAndDiff(t *testing.T) {
	h := newHands(t)
	h.commit(h.agent, "one", "a", "src/b", ".gitignore") // which ignores a file named one
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(h.agent, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pack, err := Pack(t.Context(), h.agent)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := h.clone.Take(t.Context(), pack, "mine", nil)
	if err != nil {
		t.Fatal(err)
	}
	differ := func(when string, want ...string) {
		t.Helper()
		if got, err := h.clone.Differs(t.Context(), h.agent, commit); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q, %v, want %q", when, got, err, want)
		}
	}
	differ("nothing")
	write("one", "x")
	differ("an ignored file")
	write("a", "two")
	write("src/new", "x")
	os.Remove(filepath.Join(h.agent, "src/b"))
	differ("changes", "a", "src/b", "src/new")
	h.commit(h.agent, "later", "a", "src/new")
	differ("commits that were not handed in", "a", "src/b", "src/new")

	// An agent can tell its own git to look away, or to run something.
	ran := filepath.Join(h.folder, "ran")
	run(t, h.agent, "update-index", "--assume-unchanged", "a")
	run(t, h.agent, "config", "core.fsmonitor", "touch '"+ran+"'")
	write(".git/info/exclude", "*\n")
	differ("its own git says something else", "a", "src/b", "src/new")
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command from its settings ran")
	}

	diff, err := h.clone.Diff(t.Context(), commit)
	if err != nil || !strings.Contains(diff, "3 files changed") || !strings.Contains(diff, "+++ b/src/b") || strings.Contains(diff, "later") {
		t.Errorf("the diff is %v, %s", err, diff)
	}
}

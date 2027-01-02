package node

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/steps"
)

// with restarts the node with other agents.
func (w *world) with(runner shell) {
	w.stop()
	w.runner = runner
	w.start()
}

// round is an agent's script that commits the number of the round and hands it
// in.
const round = `n=$(($(cat round 2>/dev/null || echo 0) + 1)); echo $n > round; git add round; git commit -qm "round $n"; flume pr "title $n" body; flume done`

func TestThroughTheSteps(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	told := filepath.Join(t.TempDir(), "told")
	w.with(shell{review: `cat > '` + told + `'; git --git-dir '` + w.origin + `/.git' branch --list 'vessel/*' > '` + told + `.origin'; echo "-small thing"`})

	work := w.one("checked", 1, round, "")
	work.Check = `test "$(cat round)" = 1 && test -z "$DELTA_FLUME_PASS"`
	w.list(work)
	w.hears("pull_request: https://pr/main/title 1/body", "done")
	got := w.file(told)
	for _, want := range []string{"title 1\n\nbody", "+++ b/round", "has passed", `echo $n > round`} {
		if !strings.Contains(got, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, got)
		}
	}
	if pushed, err := os.ReadFile(told + ".origin"); err != nil || len(pushed) > 0 {
		t.Errorf("it was on origin before the review: %s, %v", pushed, err)
	}
	if body := w.services.body; !strings.Contains(body, "` has passed. A second agent") || !strings.Contains(body, "- small thing") {
		t.Errorf("the pull request says %q", body)
	}
	if p, err := steps.Load(w.at(work).steps()); err != nil || p.Next != steps.Done || p.Held.Change != nil {
		t.Errorf("it is at %+v, %v", p, err)
	}

	w.list(w.one("unchecked", 1, round, ""))
	w.hears("pull_request: https://pr/main/title 1/body", "done")
	if body := w.services.body; !strings.Contains(body, "No check has run") {
		t.Errorf("the pull request says %q", body)
	}

	report := w.one("report", 1, `flume report r.html "findings <img src='data:image/png;base64,AAAA'>"; flume done`, "")
	w.list(report)
	w.hears("report: https://report/r.html/findings <img src='data:image/png;base64,AAAA'>", "done")
	if got := w.file(told); !strings.Contains(got, "findings <img src='data:image/png;base64,…'>") {
		t.Errorf("the reviewer was told:\n%s", got)
	}
}

func TestBackToTheWriter(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	told := filepath.Join(t.TempDir(), "told")

	// The check finds something in round 1, and the review in round 2.
	w.with(shell{next: `cat >> '` + told + `'; ` + round, review: `test "$(cat round)" -gt 2 || echo "too small"`})
	work := w.one("a", 1, round, "")
	work.Check = `echo "this is $(cat round)"; test "$(cat round)" -gt 1`
	w.list(work)
	w.hears("pull_request: https://pr/main/title 3/body", "done")
	got := w.file(told)
	first, second := strings.Index(got, "The check found this:"), strings.Index(got, "The review found this:\n\n- too small")
	if first < 0 || second < first || !strings.Contains(got, "this is 1") {
		t.Errorf("the writer was told:\n%s", got)
	}

	// Files that are not in the commit could be why the check passes.
	os.Remove(told)
	w.with(shell{next: `cat >> '` + told + `'; rm left; ` + round})
	w.list(w.one("b", 1, `echo x > left; `+round, ""))
	w.hears("pull_request: https://pr/main/title 2/body", "done")
	if got := w.file(told); !strings.Contains(got, "\n  left") {
		t.Errorf("the writer was told:\n%s", got)
	}
}

// TestNoProgress: a human is asked when a round changes nothing.
func TestNoProgress(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	asks := func(want ...string) {
		t.Helper()
		var heard []string
		w.until(func() bool {
			w.mu.Lock()
			defer w.mu.Unlock()
			heard = slices.Clone(w.heard)
			return len(heard) > 0
		})
		got := strings.Join(heard, "\n")
		for _, one := range append(want, "asked: ", "Nothing was handed in") {
			if !strings.Contains(got, one) {
				t.Errorf("the server heard %q, without %q", got, one)
			}
		}
		w.mu.Lock()
		w.heard = nil
		w.mu.Unlock()
	}

	w.with(shell{next: round})
	failing := w.one("check", 1, round, "")
	failing.Check = `echo "3 failed in $(date +%s) s"; exit 1`
	w.list(failing)
	asks("The check", "3 failed", "instance file")

	w.with(shell{next: "flume done", review: "echo too small"})
	stubborn := w.one("review", 1, round, "")
	w.list(stubborn)
	asks("The review", "too small", "changed nothing")

	// The human says that it is fine, and the next review hears it.
	w.with(shell{next: "flume done", review: `grep -q "small on purpose" || echo too small`})
	stubborn.Run.Run, stubborn.Update, stubborn.Task = 2, "it is small on purpose", "it is small on purpose"
	w.list(stubborn)
	w.hears("pull_request: https://pr/main/title 1/body", "done")
}

// TestTryingAgain: a step that was cut off fails the run. When a human tries
// again, the unit goes on at that step.
func TestTryingAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ok := filepath.Join(t.TempDir(), "ok")
	work := w.one("a", 1, round, round)
	work.Check = `test -f '` + ok + `' || kill -9 $$`
	w.list(work)
	w.hears("ended: the check was cut off: signal: killed")
	if err := os.WriteFile(ok, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w.with(shell{review: "echo no verdict; exit 1"})
	work.Run.Run = 2
	w.list(work)
	w.hears("ended: the review stopped: no verdict\nexit status 1")
	w.with(shell{})
	work.Run.Run, work.Check = 3, "exit 1" // it has passed already
	w.list(work)
	w.hears("pull_request: https://pr/main/title 1/body", "done")
}

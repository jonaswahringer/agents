package repo

import (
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

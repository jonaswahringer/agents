package project

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

func run(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// merge puts an instance on the default branch of a repository.
func merge(t *testing.T, repo, instance string) {
	t.Helper()
	file := filepath.Join(repo, ".delta-flume/vessels", instance+".md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("an instance\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", instance)
}

func key(project, instance string) unit.Key {
	return unit.Key{Vessel: "maintenance", Project: project, Instance: instance, Subject: "lodash"}
}

func TestFind(t *testing.T) {
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "tiro")
	run(t, origin, "init", "-q", "-b", "trunk")
	merge(t, origin, "maintenance/dependencies")
	run(t, origin, "clone", "-q", origin, clone)
	projects := New(map[string]string{"tiro": clone})
	if err := projects.Check(t.Context()); err != nil {
		t.Fatal(err)
	}

	// The clone is on a branch without the instance, which changes nothing.
	run(t, clone, "checkout", "-q", "--orphan", "other")
	run(t, clone, "rm", "-rqf", ".")
	if err := projects.Find(t.Context(), key("tiro", "dependencies")); err != nil {
		t.Errorf("a merged instance: %v", err)
	}

	// An instance merged after the clone was last fetched is found too.
	err := projects.Find(t.Context(), key("tiro", "docs"))
	if !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), "maintenance/docs") {
		t.Errorf("an instance that is not there: %v", err)
	}
	merge(t, origin, "maintenance/docs")
	var submits sync.WaitGroup
	for range 12 {
		submits.Go(func() {
			if err := projects.Find(t.Context(), key("tiro", "docs")); err != nil {
				t.Errorf("a newly merged instance, asked for many times at once: %v", err)
			}
		})
		submits.Go(func() {
			if err := projects.Find(t.Context(), key("tiro", "dcos")); !errors.Is(err, ErrUnknown) {
				t.Errorf("a misspelled instance, asked for many times at once: %v", err)
			}
		})
	}
	submits.Wait()

	// This fetch fails, because feat/one cannot be next to the old feat.
	run(t, origin, "branch", "feat")
	run(t, clone, "fetch", "-q")
	run(t, origin, "branch", "-D", "feat")
	run(t, origin, "branch", "feat/one")
	merge(t, origin, "maintenance/tests")
	if err := projects.Find(t.Context(), key("tiro", "tests")); err != nil {
		t.Errorf("a fetch that fails over another branch: %v", err)
	}

	err = projects.Find(t.Context(), key("tyro", "docs"))
	if !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), "flume knows tiro") {
		t.Errorf("a misspelled project: %v", err)
	}

	// Not reaching origin is not the same as a missing instance.
	if err := os.Rename(origin, origin+"-gone"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(origin + "-gone") })
	if err := projects.Find(t.Context(), key("tiro", "docs")); err != nil {
		t.Errorf("a known instance needs no fetch: %v", err)
	}
	if err := projects.Find(t.Context(), key("tiro", "types")); err == nil || errors.Is(err, ErrUnknown) {
		t.Errorf("origin is gone: %v", err)
	}
}

// TestFetchesAreShared counts the fetches of one project while another
// project's origin does not answer.
func TestFetchesAreShared(t *testing.T) {
	folders := map[string]string{}
	origin := t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	merge(t, origin, "maintenance/dependencies")
	for _, name := range []string{"slow", "fast"} {
		folders[name] = filepath.Join(t.TempDir(), name)
		run(t, origin, "clone", "-q", origin, folders[name])
	}
	count, release := filepath.Join(t.TempDir(), "count"), filepath.Join(t.TempDir(), "release")
	run(t, folders["fast"], "config", "remote.origin.uploadpack", "echo x >> '"+count+"'; sleep 0.3; git-upload-pack")
	run(t, folders["slow"], "config", "remote.origin.uploadpack", "until [ -e '"+release+"' ]; do sleep 0.05; done; git-upload-pack")
	projects := New(folders)

	var slow, fast sync.WaitGroup
	find := func(waits *sync.WaitGroup, project string) {
		waits.Go(func() {
			if err := projects.Find(t.Context(), key(project, "docs")); !errors.Is(err, ErrUnknown) {
				t.Errorf("%s: %v", project, err)
			}
		})
	}
	find(&slow, "slow")
	for range 12 {
		find(&fast, "fast")
	}
	fast.Wait() // while slow still waits for its origin
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	slow.Wait()
	if fetches, err := os.ReadFile(count); err != nil || len(fetches) > 2*len("x\n") {
		t.Errorf("12 callers at once made %d fetches, want at most 2 (%v)", len(fetches)/2, err)
	}
}

func TestCheckFolders(t *testing.T) {
	err := New(map[string]string{"tiro": t.TempDir(), "gone": "/does/not/exist"}).Check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "project tiro") || !strings.Contains(err.Error(), "project gone") {
		t.Errorf("want both folders named, got %v", err)
	}
}

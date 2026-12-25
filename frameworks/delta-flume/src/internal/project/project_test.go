package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

func run(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", folder, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

const example = "---\nvessel: maintenance@1\nstatus: active\nneeds: macos\n---\n# An instance\n"

func find(t *testing.T, p *Projects, k unit.Key) error {
	t.Helper()
	i, err := p.Find(t.Context(), k)
	if err == nil && (i.Vessel.String() != "maintenance@1" || !strings.Contains(i.Text, "An instance")) {
		t.Errorf("%s: got %+v", k, i)
	}
	return err
}

// merge puts an instance on the default branch of a repository.
func merge(t *testing.T, repo, instance string) {
	t.Helper()
	file := filepath.Join(repo, ".delta-flume/vessels", instance+".md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(example), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-qm", instance)
}

// memory is a store that forgets.
type memory struct {
	mu  sync.Mutex
	all []Project
}

func (m *memory) AddProject(_ context.Context, p Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.all = append(m.all, p)
	return nil
}

func (m *memory) Projects(context.Context) ([]Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.all), nil
}

// with returns projects that work in these repositories, and their folder.
func with(t *testing.T, repos map[string]string) (*Projects, string) {
	t.Helper()
	folder := t.TempDir()
	projects := New(folder, new(memory))
	for name, repo := range repos {
		if err := projects.Add(t.Context(), Project{Name: name, Repo: repo}); err != nil {
			t.Fatal(err)
		}
	}
	return projects, folder
}

func key(project, instance string) unit.Key {
	return unit.Key{Vessel: "maintenance", Project: project, Instance: instance, Subject: "lodash"}
}

func TestFind(t *testing.T) {
	origin := t.TempDir()
	run(t, origin, "init", "-q", "-b", "trunk")
	merge(t, origin, "maintenance/dependencies")
	projects, folder := with(t, map[string]string{"tiro": origin})
	if err := find(t, projects, key("tiro", "dependencies")); err != nil {
		t.Errorf("a merged instance: %v", err)
	}

	// An instance merged after the clone was last fetched is found too.
	err := find(t, projects, key("tiro", "docs"))
	if !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), "maintenance/docs") {
		t.Errorf("an instance that is not there: %v", err)
	}
	merge(t, origin, "maintenance/docs")
	var submits sync.WaitGroup
	for range 12 {
		submits.Go(func() {
			if err := find(t, projects, key("tiro", "docs")); err != nil {
				t.Errorf("a newly merged instance, asked for many times at once: %v", err)
			}
		})
		submits.Go(func() {
			if err := find(t, projects, key("tiro", "dcos")); !errors.Is(err, ErrUnknown) {
				t.Errorf("a misspelled instance, asked for many times at once: %v", err)
			}
		})
	}
	submits.Wait()

	// A branch that is in the way of a new one does not stop the fetch.
	run(t, origin, "branch", "feat")
	find(t, projects, key("tiro", "nothing"))
	run(t, origin, "branch", "-D", "feat")
	run(t, origin, "branch", "feat/one")
	merge(t, origin, "maintenance/tests")
	if err := find(t, projects, key("tiro", "tests")); err != nil {
		t.Errorf("feat became feat/one: %v", err)
	}

	// The default branch can change its name.
	run(t, origin, "branch", "-m", "trunk", "main")
	merge(t, origin, "maintenance/types")
	if err := find(t, projects, key("tiro", "types")); err != nil {
		t.Errorf("trunk became main: %v", err)
	}

	// Older versions of git can lose track of the default branch when origin
	// drops the connection at the wrong moment.
	run(t, filepath.Join(folder, "tiro.git"), "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
	if err := find(t, projects, key("tiro", "types")); err != nil {
		t.Errorf("the default branch was lost: %v", err)
	}

	// A clone that is gone is made again.
	if err := os.RemoveAll(filepath.Join(folder, "tiro.git")); err != nil {
		t.Fatal(err)
	}
	if err := find(t, projects, key("tiro", "types")); err != nil {
		t.Errorf("the clone was deleted: %v", err)
	}

	err = find(t, projects, key("tyro", "docs"))
	if !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), `"tyro"`) || strings.Contains(err.Error(), "tiro") {
		t.Errorf("a misspelled project: %v", err)
	}

	// Not reaching origin is not the same as a missing instance.
	if err := os.Rename(origin, origin+"-gone"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(origin + "-gone") })
	if err := find(t, projects, key("tiro", "docs")); err != nil {
		t.Errorf("a known instance needs no fetch: %v", err)
	}
	if err := find(t, projects, key("tiro", "styles")); err == nil || errors.Is(err, ErrUnknown) {
		t.Errorf("origin is gone: %v", err)
	}
}

// TestFetchesAreShared counts the fetches of one project while another
// project's origin does not answer.
func TestInstances(t *testing.T) {
	origin, empty := t.TempDir(), t.TempDir()
	for _, repo := range []string{origin, empty} {
		run(t, repo, "init", "-q", "-b", "trunk")
		run(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	}
	folder := filepath.Join(origin, ".delta-flume/vessels")
	merge(t, origin, "maintenance/dependencies")
	merge(t, origin, "maintenance/docs")
	for name, text := range map[string]string{
		"README.md":                example,
		"maintenance/notes.txt":    "x",
		"maintenance/old/docs.md":  example,
		"maintenance/broken.md":    "# no front matter",
		"maintenance/Not A Key.md": example,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(t, origin, "add", ".")
	run(t, origin, "commit", "-qm", "more")
	projects, _ := with(t, map[string]string{"tiro": origin, "empty": empty})
	all, err := projects.Instances(t.Context())
	if !errors.Is(err, ErrInstance) || !strings.Contains(err.Error(), "broken.md") {
		t.Errorf("the broken one: %v", err)
	}
	var keys []string
	for _, i := range all {
		keys = append(keys, i.Key("round").String())
	}
	if want := []string{"maintenance/tiro/dependencies/round", "maintenance/tiro/docs/round"}; !slices.Equal(keys, want) {
		t.Errorf("got %q, want %q", keys, want)
	}
}

func TestFetchesAreShared(t *testing.T) {
	origin := t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	merge(t, origin, "maintenance/dependencies")
	projects, folder := with(t, map[string]string{"slow": origin, "fast": origin})
	count, release := filepath.Join(t.TempDir(), "count"), filepath.Join(t.TempDir(), "release")
	run(t, filepath.Join(folder, "fast.git"), "config", "remote.origin.uploadpack", "echo x >> '"+count+"'; sleep 0.3; git-upload-pack")
	run(t, filepath.Join(folder, "slow.git"), "config", "remote.origin.uploadpack", "until [ -e '"+release+"' ]; do sleep 0.05; done; git-upload-pack")

	var slow, fast sync.WaitGroup
	ask := func(waits *sync.WaitGroup, project string) {
		waits.Go(func() {
			if err := find(t, projects, key(project, "docs")); !errors.Is(err, ErrUnknown) {
				t.Errorf("%s: %v", project, err)
			}
		})
	}
	ask(&slow, "slow")
	for range 12 {
		ask(&fast, "fast")
	}
	fast.Wait() // while slow still waits for its origin
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	slow.Wait()
	if fetches, err := os.ReadFile(count); err != nil || len(fetches) > 12*len("x\n") {
		t.Errorf("12 callers at once asked origin %d times, want twice for each of about 2 fetches (%v)", len(fetches)/2, err)
	}
}

func TestAdd(t *testing.T) {
	origin := t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	merge(t, origin, "maintenance/dependencies")
	projects, folder := with(t, map[string]string{"tiro": origin})
	if err := os.RemoveAll(filepath.Join(folder, "tiro.git")); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	for name, tc := range map[string]struct {
		in   Project
		want error
	}{
		"the same again":      {Project{"tiro", origin}, nil},
		"another repository":  {Project{"tiro", origin + "/.git"}, ErrTaken},
		"a bad name":          {Project{"../tiro", origin}, ErrInvalid},
		"no repository":       {Project{"other", " "}, ErrInvalid},
		"a flag":              {Project{"other", "--upload-pack=x"}, ErrInvalid},
		"a password":          {Project{"other", "https://me:secret@example.com/x.git"}, ErrInvalid},
		"a token as a name":   {Project{"other", "https://secret@example.com/x.git"}, ErrInvalid},
		"a broken password":   {Project{"other", "https://me:secret%zz@example.com/x.git"}, ErrInvalid},
		"a missing folder":    {Project{"other", "/does/not/exist"}, ErrInvalid},
		"a command":           {Project{"other", "ext::touch " + ran}, ErrInvalid},
		"an empty repository": {Project{"other", t.TempDir()}, ErrInvalid},
	} {
		if err := projects.Add(t.Context(), tc.in); !errors.Is(err, tc.want) || (err != nil) != (tc.want != nil) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		} else if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error shows it: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "tiro.git")); err != nil {
		t.Errorf("adding a project again must bring its clone back: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a repository's address ran a command")
	}
	if all, err := projects.List(t.Context()); err != nil || len(all) != 1 {
		t.Errorf("got %v, %v; want only tiro", all, err)
	}
}

func TestKeepFresh(t *testing.T) {
	origin := t.TempDir()
	run(t, origin, "init", "-q", "-b", "main")
	merge(t, origin, "maintenance/dependencies")
	projects, _ := with(t, map[string]string{"tiro": origin, "gone": origin})
	projects.clone(Project{"gone", origin}).Folder = "/dev/null/x"
	failed := make(chan error, 1000)
	ctx, stop := context.WithCancel(t.Context())
	var kept sync.WaitGroup
	kept.Go(func() { projects.KeepFresh(ctx, 10*time.Millisecond, func(err error) { failed <- err }) })
	defer kept.Wait()
	defer stop()

	k := key("tiro", "dependencies")
	change := func(text string, want func(vessel.Instance, error) bool) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(origin, ".delta-flume/vessels/maintenance/dependencies.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, origin, "commit", "-qam", "change")
		var i vessel.Instance
		var err error
		for range 500 {
			if i, err = projects.Instance(t.Context(), k); want(i, err) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Errorf("%q does not count: got %+v, %v", text, i, err)
	}
	invalid := func(_ vessel.Instance, err error) bool { return errors.Is(err, ErrInstance) }
	change(strings.Replace(example, "active", "paused", 1), func(i vessel.Instance, err error) bool { return err == nil && i.Paused })
	change("# No front matter\n", invalid)
	change(example, func(i vessel.Instance, err error) bool { return err == nil && !i.Paused })
	change(strings.Replace(example, "maintenance@1", "testing@1", 1), invalid)
	if err := <-failed; !strings.Contains(err.Error(), "gone") {
		t.Errorf("the project that cannot be fetched: %v", err)
	}
}

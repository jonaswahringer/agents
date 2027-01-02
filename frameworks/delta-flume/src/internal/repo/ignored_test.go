package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestIgnored(t *testing.T) {
	checkout := t.TempDir()
	sh := func(script string) {
		t.Helper()
		cmd := exec.Command("sh", "-ec", `file() { mkdir -p "$(dirname "$1")"; echo "${2:-x}" > "$1"; }; `+script)
		cmd.Dir = checkout
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	// The user's own settings say nothing about the project.
	global := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(global, []byte("[core]\nexcludesFile = "+global+".ignore\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(global+".ignore", []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	sh(`git init -q
file .gitignore "node_modules/
.env
dist
*.log"
file web/node_modules/a/node_modules/b; file "a b/dist/x"
file new/work; file notes/x
file .env; file conf/.env; file logs/a.log
file vendored/node_modules/x; git add -f .gitignore vendored; file vendored/node_modules/new
mkdir link; ln -s ../web/node_modules link/dist
file venv/.gitignore "*"; file venv/lib/x
git config core.fsmonitor "touch ran; false"
# What an agent sets in its own .git says nothing about the project either.
mkdir -p .git/info; echo new > .git/info/exclude`)
	got, err := Ignored(t.Context(), checkout)
	if want := []string{"a b/dist", "venv", "web/node_modules"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, want %q: %v", got, want, err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "ran")); err == nil {
		t.Error("a setting of the checkout ran a command")
	}
	t.Setenv("GIT_INDEX_FILE", filepath.Join(checkout, "none")) // as in a git hook
	if again, err := Ignored(t.Context(), checkout); err != nil || !slices.Equal(again, got) {
		t.Errorf("got %q with another index in the environment: %v", again, err)
	}
	os.Unsetenv("GIT_INDEX_FILE")
	// The rule takes the folder back, and not what is in it.
	sh(`mv .gitignore old; printf '*\n!dist/\n' > .gitignore; file dist/x`)
	if got, err := Ignored(t.Context(), checkout); err != nil || slices.Contains(got, "a b/dist") || slices.Contains(got, "dist") || !slices.Contains(got, "web") {
		t.Errorf("got %q where dist is not ignored: %v", got, err)
	}
	sh(`mv old .gitignore; rm -r web "a b" venv dist`)
	if got, err := Ignored(t.Context(), checkout); err != nil || got != nil {
		t.Errorf("got %q where nothing is named: %v", got, err)
	}
	sh(`mv .git real; ln -s real .git`)
	if got, err := Ignored(t.Context(), checkout); err == nil || got != nil {
		t.Errorf("got %q through a link", got)
	}
	sh(`rm .git; mv real .git; echo broken > .git/index`)
	if got, err := Ignored(t.Context(), checkout); err == nil || got != nil {
		t.Errorf("got %q without knowing what git has", got)
	}
	sh(`rm .git/index; mkfifo .git/index`)
	if got, err := Ignored(t.Context(), checkout); err == nil || got != nil {
		t.Errorf("got %q from a pipe", got)
	}
}

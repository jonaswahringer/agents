package unit

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestParseKeyRoundTrips(t *testing.T) {
	for _, s := range []string{
		"maintenance/tiro/dependencies/lodash",
		"maintenance/tiro/dependencies/@types/node",
		"maintenance/delta-flume/dependencies/github.com/BurntSushi/toml",
		"maintenance/tiro/doc/docs/setup.md",
	} {
		k, err := ParseKey(s)
		if err != nil {
			t.Errorf("ParseKey(%q): %v", s, err)
			continue
		}
		if got := k.String(); got != s {
			t.Errorf("ParseKey(%q).String() = %q", s, got)
		}
	}
}

func TestParseKeyRejects(t *testing.T) {
	for _, s := range []string{
		"",
		"maintenance/tiro/dep",
		"maintenance/tiro/dependencies/",
		"Maintenance/tiro/dependencies/lodash",
		"maintenance//dependencies/lodash",
		"maintenance/tiro/dependencies/a//b",
		"maintenance/tiro/dependencies/lodash/",
		"maintenance/tiro/dependencies/lo dash",
		"maintenance/tiro/dependencies/lo\tdash",
	} {
		if k, err := ParseKey(s); err == nil {
			t.Errorf("ParseKey(%q) = %+v, want an error", s, k)
		}
	}
}

// TestBranch asks git whether it takes the names, all in one repository.
func TestBranch(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil {
			t.Errorf("git %v: %s", args, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "x")
	key := func(subject string) Key {
		return Key{Vessel: "maintenance", Project: "tiro", Instance: "a..b.lock", Subject: subject}
	}
	if got := key("@types/node").Branch(3); !regexp.MustCompile(`^vessel/maintenance/a-b-lock/types-node-[0-9a-f]{8}-3$`).MatchString(got) {
		t.Errorf("got %s", got)
	}
	for _, subject := range []string{
		"lodash", "Lodash", "v8", "v8-1/node", "日本", "中国", "a:b", "a@b", ".env", "x.lock", "x../..y", "~^:?*[\\@{ä...", strings.Repeat("x", 250),
	} {
		git("branch", key(subject).Branch(3))
	}
}

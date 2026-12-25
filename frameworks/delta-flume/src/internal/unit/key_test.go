package unit

import (
	"os/exec"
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

// TestBranch asks git whether it takes each name.
func TestBranch(t *testing.T) {
	for subject, want := range map[string]string{
		"lodash":         "vessel/maintenance/dependencies/lodash-3",
		"@types/node":    "vessel/maintenance/dependencies/-types/node-3",
		"docs/a.md":      "vessel/maintenance/dependencies/docs/a.md-3",
		".env":           "vessel/maintenance/dependencies/-env-3",
		"a.lock/b":       "vessel/maintenance/dependencies/a.lock-/b-3",
		"x../..y":        "",
		"~^:?*[\\@{ä...": "",
	} {
		k := Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject}
		got := k.Branch(3)
		if want != "" && got != want {
			t.Errorf("%s: got %s, want %s", subject, got, want)
		}
		if out, err := exec.Command("git", "check-ref-format", "--branch", got).CombinedOutput(); err != nil {
			t.Errorf("%s: git refuses %s: %s", subject, got, out)
		}
	}
}

package unit

import (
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

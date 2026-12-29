package inbox

import (
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

func TestTitle(t *testing.T) {
	for _, tc := range []struct{ subject, message, want string }{
		{"the-loki-d0c3", "The Loki dashboard scrolls 2 px sideways on a phone that is 390 px wide. Fix that.", "The Loki dashboard scrolls 2 px sideways on a…"},
		{"lodash", "lodash 4.17.20 → 4.17.21", "lodash 4.17.20 → 4.17.21"},
		{"x", "Is it safe? I think so.", "Is it safe?"},
		{"x", "Use a tool, e.g. jq, for this. Then stop.", "Use a tool, e.g. jq, for this"},
		{"x", "\n## Fix the docs\n\nThey are old.", "Fix the docs"},
		{"x", "Wait...", "Wait..."},
		{"x", " \n ", "x"},
		{"x", "", "x"},
		{"round", "This is the regular round of Sunday, 27 December 2026, 05:00. Look through everything.", "Regular round of dependencies"},
		{"x", strings.Repeat("words, ", 20), strings.TrimSuffix(strings.Repeat("words, ", 7), ", ") + "…"},
		{"x", strings.Repeat("ü", 100), strings.Repeat("ü", 50) + "…"},
	} {
		key := unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: tc.subject}
		if got := title(key, tc.message); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.message, got, tc.want)
		}
	}
}

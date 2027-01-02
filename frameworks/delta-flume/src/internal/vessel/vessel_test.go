package vessel

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jonaswahringer/delta-flume/vessels"
)

func TestInstance(t *testing.T) {
	got, err := ParseInstance([]byte("---\nvessel: maintenance@2\nstatus: paused\nallowance_minutes: 30\nneeds: macos\nmay_change_ci: true\ncheck: npm test\nschedule: every sunday at 05:00\n---\n\n# Docs\n\ntext\n"))
	want := Instance{
		Vessel: Ref{"maintenance", 2}, Paused: true, Allowance: 30 * time.Minute, Needs: []string{"macos"},
		Schedule: Schedule{often: weekly, weekday: time.Sunday, hour: 5}, MayChangeCI: true, Check: "npm test", Text: "# Docs\n\ntext\n",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	got, err = ParseInstance([]byte("---\r\nvessel: maintenance@1\r\nstatus: active\r\nneeds: [macos, docker]\r\n---\r\n"))
	if err != nil || got.Allowance != DefaultAllowance || got.Paused || got.MayChangeCI || len(got.Needs) != 2 {
		t.Errorf("got %+v, %v", got, err)
	}
	for file, says := range map[string]string{
		"# Docs\n":                                                      "must start with front matter",
		"---\nvessel: maintenance@1\n":                                  "no closing line",
		"---\nstatus: active\n---\n":                                    "names no vessel",
		"---\nvessel: maintenance\n---\n":                               "want a type and its version",
		"---\nvessel: maintenance@1\n---\n":                             `status is ""`,
		"---\nvessel: m@1\nstatus: on\n---\n":                           `status is "on"`,
		"---\nvessel: m@1\nstate: active\n---\n":                        "state not found",
		"---\nvessel: ../m@1\nstatus: on\n---\n":                        "want a type and its version",
		"---\nvessel: m@1\nstatus: active\nallowance_minutes: 0\n---\n": "allowance_minutes is 0",
		"---\nvessel: m@1\nstatus: active\nschedule: weekly\n---\n":     `want "every day at 05:00"`,
	} {
		if _, err := ParseInstance([]byte(file)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: got %v, want %q", file, err, says)
		}
	}
}

func TestType(t *testing.T) {
	files := fstest.MapFS{
		"a@1.md": {Data: []byte("---\noutputs:\n  report: not_needed\nreads_web: true\n---\n# A\n")},
		"b@1.md": {Data: []byte("---\noutputs:\n  report: maybe\n---\n")},
		"c@1.md": {Data: []byte("---\n---\n")},
	}
	if got, err := ReadType(files, Ref{"a", 1}); err != nil || got.Outputs["report"] != NotNeeded || !got.ReadsWeb || got.Text != "# A\n" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := ReadType(files, Ref{"a", 2}); !errors.Is(err, ErrNoType) {
		t.Errorf("a missing version: %v", err)
	}
	for _, name := range []string{"b", "c"} {
		if _, err := ReadType(files, Ref{name, 1}); err == nil || errors.Is(err, ErrNoType) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// TestTheTypesThatShip reads every type that comes with delta-flume.
func TestTheTypesThatShip(t *testing.T) {
	files, err := fs.Glob(vessels.Files, "*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("got %v, %v", files, err)
	}
	for _, file := range files {
		var ref Ref
		if err := ref.UnmarshalText([]byte(strings.TrimSuffix(file, ".md"))); err != nil {
			t.Error(err)
			continue
		}
		if _, err := ReadType(vessels.Files, ref); err != nil {
			t.Error(err)
		}
	}
}

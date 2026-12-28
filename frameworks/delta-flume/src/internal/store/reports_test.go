package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// TestReports: one that nobody has read outlives the unit's next message.
func TestReports(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "x.db"))
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	run := func(message string, handIn func(u *unit.Unit) error) {
		t.Helper()
		for _, step := range []func(u *unit.Unit) error{
			func(u *unit.Unit) error { return u.Start("mac", unit.Terms{VesselVersion: 1}, at) },
			handIn,
			func(u *unit.Unit) error { return u.Done(at) },
		} {
			if err := db.Change(t.Context(), key("vite"), func(u *unit.Unit) (*unit.Unit, string, error) {
				in := unit.Submission{Key: key("vite"), Message: message, Priority: unit.Low, TriggerName: "scan"}
				if u == nil {
					first := unit.New(in, at)
					u = &first
				} else if _, err := u.Receive(in, at); err != nil {
					return nil, "", err
				}
				return u, "", step(u)
			}); err != nil {
				t.Fatal(err)
			}
		}
		at = at.Add(time.Minute)
	}
	report := func(url string) func(u *unit.Unit) error {
		return func(u *unit.Unit) error { return u.HandIn("report", url, false, at) }
	}
	run("one", report("https://r/1"))
	run("two", func(*unit.Unit) error { return nil })
	run("three", report("https://r/1")) // the same place, and something new
	run("four", func(u *unit.Unit) error { return u.HandIn("pull_request", "https://pr", true, at) })

	unread, err := db.UnreadReports(t.Context())
	if err != nil || len(unread) != 2 || unread[0].Message != "three" || unread[1].Message != "one" || unread[1].URL != "https://r/1" {
		t.Fatalf("got %+v, %v", unread, err)
	}
	for range 2 { // opening it again is fine
		opened, err := db.OpenReport(t.Context(), unread[1].ID, at)
		if err != nil || opened == nil || opened.Message != "one" {
			t.Fatalf("got %+v, %v", opened, err)
		}
		at = at.Add(time.Minute)
	}
	unread, _ = db.UnreadReports(t.Context())
	read, err := db.ReadReports(t.Context(), 10)
	if err != nil || len(unread) != 1 || len(read) != 1 || !read[0].ReadAt.Equal(at.Add(-2*time.Minute)) {
		t.Errorf("unread %+v, read %+v, %v", unread, read, err)
	}
	if none, err := db.OpenReport(t.Context(), "none", at); none != nil || err != nil {
		t.Errorf("one that is not there: %+v, %v", none, err)
	}
}

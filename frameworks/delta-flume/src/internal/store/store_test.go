package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

var at = time.Date(2026, 12, 23, 7, 2, 0, 123, time.UTC)

func key(subject string) unit.Key {
	return unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject}
}

func newUnit(subject, message string) unit.Unit {
	return unit.New(unit.Submission{
		Key: key(subject), Message: message, Priority: unit.High,
		TriggerName: "scan", TriggeredBy: "server", TriggeredAt: at,
	}, at)
}

func open(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// add stores a new unit.
func add(t *testing.T, db *DB, u unit.Unit, detail string) {
	t.Helper()
	err := db.Change(t.Context(), u.Key, func(old *unit.Unit) (*unit.Unit, string, error) {
		if old != nil {
			return nil, "", fmt.Errorf("%s is already there", u.Key)
		}
		return &u, detail, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// move takes one step on a stored unit.
func move(t *testing.T, db *DB, k unit.Key, detail string, step func(*unit.Unit) error) {
	t.Helper()
	err := db.Change(t.Context(), k, func(u *unit.Unit) (*unit.Unit, string, error) {
		return u, detail, step(u)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func units(t *testing.T, db *DB) []unit.Unit {
	t.Helper()
	all, err := db.Units(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// lines returns the log as "status: detail".
func lines(t *testing.T, db *DB, k unit.Key, limit int) []string {
	t.Helper()
	entries, err := db.Log(t.Context(), k, limit)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, e := range entries {
		got = append(got, fmt.Sprintf("%s: %s", e.Status, e.Detail))
	}
	return got
}

func TestUnitAndLogSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "folder", "flume.db")
	db := open(t, path)
	vite := newUnit("vite", `<b>vite</b> 7.1 has a "security" fix`)
	add(t, db, vite, "a first message")
	move(t, db, vite.Key, "on minj", func(u *unit.Unit) error { return u.Start("minj", 1, at.Add(time.Minute)) })
	move(t, db, vite.Key, "a newer message", func(u *unit.Unit) error {
		s := u.Submission
		s.Message = "vite 7.2 has one too"
		_, err := u.Receive(s, at.Add(2*time.Minute))
		return err
	})
	move(t, db, vite.Key, "PR #7", func(u *unit.Unit) error { return u.OpenPR("https://example.com/pull/7", at.Add(3*time.Minute)) })
	before := units(t, db)
	if len(before) != 1 {
		t.Fatalf("got %d units, want 1", len(before))
	}
	// A field nobody filled in here would hide that it is not stored.
	for i, v := 0, reflect.ValueOf(before[0]); i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Errorf("the test leaves %s empty", v.Type().Field(i).Name)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = open(t, path)
	if after := units(t, db); !reflect.DeepEqual(after, before) {
		t.Errorf("after a restart:\ngot  %+v\nwant %+v", after, before)
	}
	want := []string{"queued: a first message", "running: on minj", "running: a newer message", "queued: PR #7"}
	if got := lines(t, db, vite.Key, 10); !slices.Equal(got, want) {
		t.Errorf("log after a restart:\ngot  %q\nwant %q", got, want)
	}
	entries, err := db.Log(t.Context(), vite.Key, 1)
	if err != nil || !entries[0].At.Equal(at.Add(3*time.Minute)) || entries[0].Key != vite.Key {
		t.Errorf("last entry = %+v, %v", entries, err)
	}
}

func TestNothingIsWrittenWhenAStepWritesNothing(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	vite := newUnit("vite", "one")
	add(t, db, vite, "a first message")
	refused := errors.New("refused")
	for name, tc := range map[string]struct {
		step func(*unit.Unit) (*unit.Unit, string, error)
		want error
	}{
		"a step that fails": {func(u *unit.Unit) (*unit.Unit, string, error) { u.Message = "two"; return u, "x", refused }, refused},
		"a dropped message": {func(u *unit.Unit) (*unit.Unit, string, error) { u.Message = "two"; return nil, "x", nil }, nil},
	} {
		if err := db.Change(t.Context(), vite.Key, tc.step); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	other := newUnit("lodash", "two")
	if err := db.Change(t.Context(), vite.Key, func(*unit.Unit) (*unit.Unit, string, error) { return &other, "x", nil }); err == nil {
		t.Error("saving a unit under another unit's key must fail")
	}
	// The unit goes first, so a log line that cannot be written shows
	// whether the unit is taken back with it.
	if _, err := db.sql.Exec("CREATE TRIGGER full BEFORE INSERT ON log BEGIN SELECT RAISE(ABORT, 'disk full'); END"); err != nil {
		t.Fatal(err)
	}
	if err := db.Change(t.Context(), vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) { return u, "x", u.Start("minj", 1, at) }); err == nil {
		t.Error("a log line that cannot be written must fail the change")
	}
	if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{vite}) {
		t.Errorf("the units changed: %+v", got)
	}
	if got := lines(t, db, unit.Key{}, 10); len(got) != 1 {
		t.Errorf("the log changed: %q", got)
	}
}

// Of many nodes that try to start the same unit at once, one gets it.
func TestOnlyOneChangeWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flume.db")
	dbs := []*DB{open(t, path), open(t, path)}
	vite := newUnit("vite", "one")
	add(t, dbs[0], vite, "a first message")
	var wg sync.WaitGroup
	won := make(chan string, 40)
	for i := range 40 {
		wg.Go(func() {
			node := fmt.Sprintf("node-%d", i)
			err := dbs[i%2].Change(context.Background(), vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) {
				return u, node, u.Start(node, 1, at)
			})
			if err == nil {
				won <- node
			}
		})
	}
	wg.Wait()
	close(won)
	winner := <-won
	if len(won) > 0 || units(t, dbs[0])[0].RoutedTo != winner {
		t.Errorf("%d more nodes won after %s; stored: %+v", len(won), winner, units(t, dbs[0]))
	}
	if got := lines(t, dbs[1], vite.Key, 50); !slices.Equal(got, []string{"queued: a first message", "running: " + winner}) {
		t.Errorf("log: %q", got)
	}
}

// Changes that arrive together wait for each other. None fails or gets lost.
func TestChangesWaitForEachOther(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	vite := newUnit("vite", "first")
	add(t, db, vite, "first")
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			err := db.Change(context.Background(), vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) {
				s := u.Submission
				s.Message += "."
				_, err := u.Receive(s, at)
				return u, s.Message, err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, want := units(t, db)[0].Message, "first"+strings.Repeat(".", 40); got != want {
		t.Errorf("message = %q, want 40 dots", got)
	}
	if got := lines(t, db, vite.Key, 100); len(got) != 41 {
		t.Errorf("the log has %d lines, want 41", len(got))
	}
}

func TestLogPicksTheNewestLines(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	add(t, db, newUnit("vite", "one"), "vite 1")
	add(t, db, newUnit("lodash", "one"), "lodash 1")
	move(t, db, key("vite"), "vite 2", func(u *unit.Unit) error { return u.Fail(at) })
	move(t, db, key("vite"), "vite 3", func(u *unit.Unit) error { return u.Retry(at) })
	for _, tc := range []struct {
		key   unit.Key
		limit int
		want  []string
	}{
		{key("vite"), 2, []string{"failed: vite 2", "queued: vite 3"}},
		{unit.Key{}, 3, []string{"queued: lodash 1", "failed: vite 2", "queued: vite 3"}},
		{key("react"), 5, []string{}},
	} {
		if got := lines(t, db, tc.key, tc.limit); !slices.Equal(got, tc.want) {
			t.Errorf("Log(%v, %d) = %q, want %q", tc.key, tc.limit, got, tc.want)
		}
	}
}

func TestOpenRefusesAnotherVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flume.db")
	db := open(t, path)
	if _, err := db.sql.Exec("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err := Open(t.Context(), path); err == nil {
		db.Close()
		t.Error("a file with another version must be refused")
	}
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

var at = time.Date(2026, 12, 23, 7, 2, 0, 123e6, time.UTC)

func key(subject string) unit.Key {
	return unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject}
}

// newUnit is a unit as the store returns it once it was added with the detail
// "a first message".
func newUnit(subject, message string) unit.Unit {
	u := unit.New(unit.Submission{
		Key: key(subject), Message: message, Priority: unit.High,
		TriggerName: "scan", TriggeredBy: "server", TriggeredAt: at,
	}, at)
	u.Detail = "a first message"
	return u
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
	// want takes the same steps without ever being stored.
	want := vite
	both := func(detail string, step func(*unit.Unit) error) {
		t.Helper()
		if err := step(&want); err != nil {
			t.Fatal(err)
		}
		want.Detail = detail
		move(t, db, vite.Key, detail, step)
		if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{want}) {
			t.Errorf("after %q:\ngot  %+v\nwant %+v", detail, got, want)
		}
	}
	both("on minj", func(u *unit.Unit) error {
		return u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at.Add(time.Minute))
	})
	both("PR #7", func(u *unit.Unit) error {
		return u.HandIn("pull_request", "https://example.com/pull/7", true, at.Add(2*time.Minute))
	})
	both("which one?", func(u *unit.Unit) error { return u.Ask(at.Add(3 * time.Minute)) })
	both("answered", func(u *unit.Unit) error { return u.Answer("the first", at.Add(4*time.Minute)) })
	both("a newer message", func(u *unit.Unit) error {
		_, err := u.Receive(unit.Submission{
			Key: vite.Key, Message: "vite 7.2 has one too", Priority: unit.Critical,
			TriggerName: "submit", TriggeredBy: "a human", TriggeredAt: at.Add(5 * time.Minute),
		}, at.Add(5*time.Minute))
		u.Returned = 2 // which it cannot be here, but it has to be stored
		return err
	})
	// A field nobody filled in here would hide that it is not stored.
	for i, v := 0, reflect.ValueOf(want); i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Errorf("the test leaves %s empty", v.Type().Field(i).Name)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = open(t, path)
	if after := units(t, db); !reflect.DeepEqual(after, []unit.Unit{want}) {
		t.Errorf("after a restart:\ngot  %+v\nwant %+v", after, want)
	}
	steps := []string{"queued: a first message", "running: on minj", "running: PR #7", "input_required: which one?", "queued: answered", "queued: a newer message"}
	if got := lines(t, db, vite.Key, 10); !slices.Equal(got, steps) {
		t.Errorf("log after a restart:\ngot  %q\nwant %q", got, steps)
	}
	entries, err := db.Log(t.Context(), vite.Key, 10)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range entries {
		if !e.At.Equal(at.Add(time.Duration(i)*time.Minute)) || e.Key != vite.Key {
			t.Errorf("entry %d is for %s at %s", i, e.Key, e.At)
		}
	}
}

// TestTextIsNeverRunAsSQL puts SQL into every text a unit has. It must come
// back as it went in, and leave the other unit alone.
func TestTextIsNeverRunAsSQL(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	other := newUnit("vite", "a message")
	add(t, db, other, "a first message")

	for _, sql := range []string{
		`'; DROP TABLE units; --`,
		`"; DELETE FROM log; --`,
		`' OR '1'='1`,
		`x', 'x'); UPDATE units SET status = 'landed'; --`,
		`? ?1 :key @key $key %s %d \' \\`,
		"a zero byte \x00' and a new line\n--",
	} {
		// A key takes no such text, so everything else gets it.
		u := newUnit("lodash", sql)
		u.Status, u.RoutedTo, u.TriggerName, u.TriggeredBy = unit.Status(sql), sql, sql, sql
		u.Branch, u.Given, u.Note, u.Detail = sql, sql, sql, sql
		u.Outputs = []unit.Output{{Kind: sql, URL: sql, Decision: unit.Decision(sql)}}
		move := func(old *unit.Unit) (*unit.Unit, string, error) { return &u, sql, nil }
		if err := db.Change(t.Context(), u.Key, move); err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
		if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{u, other}) {
			t.Errorf("%q: the units are now %+v", sql, got)
		}
		if got, err := db.Units(t.Context(), unit.Status(sql)); err != nil || !reflect.DeepEqual(got, []unit.Unit{u}) {
			t.Errorf("%q as a status: got %+v, %v", sql, got, err)
		}
		if got, err := db.Log(t.Context(), unit.Key{Subject: sql}, 100); err != nil || len(got) != 0 {
			t.Errorf("%q in a key: got %+v, %v", sql, got, err)
		}
		if got := lines(t, db, u.Key, 1); !slices.Equal(got, []string{sql + ": " + sql}) {
			t.Errorf("%q in the log: got %q", sql, got)
		}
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
	if _, err := db.write.Exec("CREATE TRIGGER full BEFORE INSERT ON log BEGIN SELECT RAISE(ABORT, 'disk full'); END"); err != nil {
		t.Fatal(err)
	}
	if err := db.Change(t.Context(), vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) {
		return u, "x", u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at)
	}); err == nil {
		t.Error("a log line that cannot be written must fail the change")
	}
	if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{vite}) {
		t.Errorf("the units changed: %+v", got)
	}
	if got := lines(t, db, unit.Key{}, 10); len(got) != 1 {
		t.Errorf("the log changed: %q", got)
	}
}

// Of many nodes that try to start the same unit at once, one gets it, also
// when two servers have the file open by mistake.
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
				return u, node, u.Start(node, unit.Terms{VesselVersion: 1, Allowance: 60}, at)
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

// Changes that arrive together wait for each other, also when two servers
// have the file open by mistake. None fails or gets lost.
func TestChangesWaitForEachOther(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flume.db")
	db, other := open(t, path), open(t, path)
	vite := newUnit("vite", "first")
	add(t, db, vite, "first")
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			err := []*DB{db, other}[i%2].Change(context.Background(), vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) {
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

// fail is a run that ends badly.
func fail(u *unit.Unit) error {
	return errors.Join(u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at), u.Fail(at))
}

func TestLogPicksTheNewestLines(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	add(t, db, newUnit("vite", "one"), "vite 1")
	add(t, db, newUnit("lodash", "one"), "lodash 1")
	move(t, db, key("vite"), "vite 2", fail)
	move(t, db, key("vite"), "vite 3", func(u *unit.Unit) error { return u.Retry("", at) })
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

func TestUnitsWithAStatus(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	for _, name := range []string{"react", "lodash", "vite"} {
		add(t, db, newUnit(name, "one"), "a first message")
	}
	move(t, db, key("vite"), "on minj", func(u *unit.Unit) error { return u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at) })
	move(t, db, key("react"), "no start", fail)
	for _, tc := range []struct {
		statuses []unit.Status
		want     []string
	}{
		{nil, []string{"lodash", "react", "vite"}},
		{[]unit.Status{unit.Queued}, []string{"lodash"}},
		{[]unit.Status{unit.Running, unit.Failed}, []string{"react", "vite"}},
		{[]unit.Status{unit.Landed}, nil},
	} {
		all, err := db.Units(t.Context(), tc.statuses...)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, u := range all {
			got = append(got, u.Key.Subject)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("Units(%v) = %q, want %q", tc.statuses, got, tc.want)
		}
	}
}

// Reading must not wait for a change that is still going on, and must not
// see half of it.
func TestReadsGoOnDuringAChange(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	vite := newUnit("vite", "one")
	add(t, db, vite, "a first message")
	err := db.inTx(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE units SET message = 'half done'"); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		all, err := db.Units(ctx)
		if err == nil && all[0].Message != "one" {
			t.Errorf("a read saw %q", all[0].Message)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

// The driver passes settings on without checking them, so a typing mistake
// in one would go unnoticed. These are the ones that keep the data safe.
func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flume.db")
	db := open(t, path)
	for _, tc := range []struct {
		pool       *sql.DB
		name, want string
	}{
		{db.write, "journal_mode", "wal"},
		{db.write, "synchronous", "2"},
		{db.write, "fullfsync", "1"},
		{db.read, "fullfsync", "1"},
		{db.write, "busy_timeout", "5000"},
		{db.read, "busy_timeout", "5000"},
	} {
		var got string
		if err := tc.pool.QueryRow("PRAGMA " + tc.name).Scan(&got); err != nil || got != tc.want {
			t.Errorf("%s = %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
	if _, err := db.read.Exec("DELETE FROM units"); err == nil {
		t.Error("a reading connection must not be able to write")
	}
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want only its owner to read it", filepath.Base(file), info.Mode())
		}
	}
}

// With many finished units, the few that matter must be found by an index.
func TestQueriesUseAnIndex(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	check := func(text string, args ...any) {
		t.Helper()
		plan, err := query(t.Context(), db.read, func(row scanner) (step string, err error) {
			var skip int
			return step, row.Scan(&skip, &skip, &skip, &step)
		}, "EXPLAIN QUERY PLAN "+text, args...)
		if err != nil {
			t.Fatal(err)
		}
		for _, step := range plan {
			if strings.HasPrefix(step, "SCAN units") || strings.HasPrefix(step, "SCAN log") || strings.HasPrefix(step, "SCAN tokens") || strings.HasPrefix(step, "SCAN reports") {
				t.Errorf("%s\nreads a whole table: %q", text, plan)
			}
		}
	}
	check(unitByKey, "a")
	check(tokenByHash, "a")
	check(unreadReports)
	check(readReports, 20)
	check(reportByID, "x")
	text, args := unitsWith([]unit.Status{unit.Queued, unit.Running})
	check(text, args...)
	text, args = newestLines(key("vite"), 10)
	check(text, args...)
}

// A caller that gives up must not leave half a change behind, or a
// transaction that blocks the ones after it.
func TestCancelledChange(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	vite := newUnit("vite", "one")
	add(t, db, vite, "a first message")
	ctx, cancel := context.WithCancel(t.Context())
	err := db.Change(ctx, vite.Key, func(u *unit.Unit) (*unit.Unit, string, error) {
		cancel()
		return u, "too late", u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at)
	})
	if err == nil {
		t.Error("a cancelled change must fail")
	}
	if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{vite}) {
		t.Errorf("the cancelled change was saved: %+v", got)
	}
	move(t, db, vite.Key, "on minj", func(u *unit.Unit) error { return u.Start("minj", unit.Terms{VesselVersion: 1, Allowance: 60}, at) })
}

func TestUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "flume.db")
	db := open(t, path)
	vite := newUnit("vite", "one")
	add(t, db, vite, "a first message")
	db.Close()
	released := schema
	t.Cleanup(func() { schema = released })

	// A step that fails halfway leaves the file as it was.
	schema = append(slices.Clone(released), "CREATE TABLE extra (id INTEGER) STRICT; nonsense")
	if db, err := Open(t.Context(), path); err == nil {
		db.Close()
		t.Fatal("a failed upgrade must be reported")
	}
	// The same file then takes the right step, and only that one.
	schema = append(slices.Clone(released), "CREATE TABLE extra (id INTEGER) STRICT")
	db = open(t, path)
	if got := units(t, db); !reflect.DeepEqual(got, []unit.Unit{vite}) {
		t.Errorf("after the upgrade: %+v", got)
	}
	db.Close()

	// An older flume must not touch the newer file.
	schema = released
	if db, err := Open(t.Context(), path); err == nil {
		db.Close()
		t.Error("a file from a newer flume must be refused")
	}
}

// What an agent asked must not be lost when something else happens to its
// unit meanwhile, such as a decision on an output.
func TestTheQuestionStays(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "flume.db"))
	add(t, db, newUnit("vite", "one"), "a first message")
	step := func(detail string, do func(u *unit.Unit) error) {
		t.Helper()
		if err := db.Change(t.Context(), key("vite"), func(u *unit.Unit) (*unit.Unit, string, error) { return u, detail, do(u) }); err != nil {
			t.Fatal(err)
		}
	}
	step("started", func(u *unit.Unit) error { return u.Start("mac", unit.Terms{}, at) })
	step("handed in", func(u *unit.Unit) error { return u.HandIn("pull_request", "pr", true, at) })
	step("MIT or GPL?", func(u *unit.Unit) error { return u.Ask(at) })
	step("accepted", func(u *unit.Unit) error { return u.Accept("pr", at) })
	units, err := db.Units(t.Context(), unit.InputRequired)
	if err != nil || len(units) != 1 || units[0].Detail != "MIT or GPL?" {
		t.Errorf("got %+v, %v", units, err)
	}
	step("answered", func(u *unit.Unit) error { return u.Answer("MIT", at) })
	if units, _ = db.Units(t.Context(), unit.Queued); len(units) != 1 || units[0].Detail != "answered" {
		t.Errorf("after the answer: %+v", units)
	}
}

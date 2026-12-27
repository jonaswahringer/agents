// Package store keeps what the server knows in one SQLite file: every unit
// with the log of what happened to it, the projects and the tokens. Only the
// server opens the file.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the SQLite driver, in pure Go

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// schema brings a file up to date, one step per version: a file at version 1
// has had schema[0]. Never change a step that a release has shipped; add one.
//
// Times are milliseconds since 1970, UTC, and 0 when not set.
var schema = []string{`
CREATE TABLE units (
  id             INTEGER PRIMARY KEY,
  key            TEXT NOT NULL UNIQUE,
  status         TEXT NOT NULL,
  priority       INTEGER NOT NULL,
  unread         INTEGER NOT NULL,
  routed_to      TEXT NOT NULL,
  vessel_version INTEGER NOT NULL,
  outputs        TEXT NOT NULL, -- JSON
  trigger_name   TEXT NOT NULL,
  triggered_by   TEXT NOT NULL,
  triggered_at   INTEGER NOT NULL,
  queued_at      INTEGER NOT NULL,
  started_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  message        TEXT NOT NULL
) STRICT;
CREATE INDEX units_by_status ON units (status);

CREATE TABLE log (
  id      INTEGER PRIMARY KEY,
  unit_id INTEGER NOT NULL, -- units.id
  at      INTEGER NOT NULL,
  status  TEXT NOT NULL,
  detail  TEXT NOT NULL
) STRICT;
CREATE INDEX log_by_unit ON log (unit_id);
`, `
CREATE TABLE projects (
  name TEXT PRIMARY KEY,
  repo TEXT NOT NULL
) STRICT;

CREATE TABLE tokens (
  name       TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,
  hash       TEXT NOT NULL UNIQUE, -- of the secret, which is not stored
  created_at INTEGER NOT NULL
) STRICT;
`, `
ALTER TABLE units ADD COLUMN run INTEGER NOT NULL DEFAULT 0;
ALTER TABLE units ADD COLUMN branch TEXT NOT NULL DEFAULT '';
ALTER TABLE units ADD COLUMN given TEXT NOT NULL DEFAULT '';
ALTER TABLE units ADD COLUMN allowance INTEGER NOT NULL DEFAULT 0;
ALTER TABLE units ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE units ADD COLUMN detail TEXT NOT NULL DEFAULT ''; -- of the last log line
`, `
ALTER TABLE units ADD COLUMN returned INTEGER NOT NULL DEFAULT 0;
`, `
DROP INDEX units_by_status;
CREATE INDEX units_by_status ON units (status, updated_at);

CREATE TABLE devices ( -- that get a push
  name    TEXT PRIMARY KEY,
  address TEXT NOT NULL,
  key     TEXT NOT NULL,
  tested  INTEGER NOT NULL
) STRICT;

CREATE TABLE pushes ( -- the newest one about each topic on each device
  device TEXT NOT NULL,
  topic  TEXT NOT NULL,
  about  TEXT NOT NULL,
  mark   TEXT NOT NULL,
  open   INTEGER NOT NULL,
  at     INTEGER NOT NULL,
  PRIMARY KEY (device, topic)
) STRICT, WITHOUT ROWID;
`, `
CREATE TABLE reports (
  id      TEXT PRIMARY KEY,
  key     TEXT NOT NULL,    -- of its unit
  message TEXT NOT NULL,    -- what the unit was about
  url     TEXT NOT NULL,
  at      INTEGER NOT NULL,
  read_at INTEGER NOT NULL
) STRICT;
CREATE INDEX reports_by_time ON reports (read_at > 0, at);
`, `
CREATE TABLE schedules (
  key       TEXT PRIMARY KEY, -- of the unit that the schedule starts
  schedule  TEXT NOT NULL,
  looked_at INTEGER NOT NULL
) STRICT;
`, `
ALTER TABLE units ADD COLUMN stands INTEGER NOT NULL DEFAULT 0;
`, `
DROP TABLE devices; -- the apps on them have to register anew
DELETE FROM pushes;
CREATE TABLE devices ( -- that get a push
  name    TEXT PRIMARY KEY,
  code    TEXT NOT NULL UNIQUE, -- that the app on it shows to register
  address TEXT NOT NULL,        -- empty until it has
  key     TEXT NOT NULL,
  tested  INTEGER NOT NULL
) STRICT;
`}

// Entry is one line of the log: a step a unit took.
type Entry struct {
	At  time.Time `json:"at"`
	Key unit.Key  `json:"key"`
	// Status is the unit's status after the step.
	Status unit.Status `json:"status"`
	// Detail says what happened, such as the question an agent asked.
	Detail string `json:"detail"`
}

// DB is an open store. SQLite lets one connection write at a time, so there
// is one for writing, which changes wait for in turn. Reads have their own
// connections and never wait for a write.
type DB struct{ write, read *sql.DB }

// readers is how many reads can run at the same time.
const readers = 8

// Open opens the store at path. It creates the file and its folder if they
// are missing.
func Open(ctx context.Context, path string) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Create the file here, so that only its owner can read it. SQLite gives
	// the files it adds next to it the same mode.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	db := new(DB)
	if db.write, err = connect(path, 1,
		"journal_mode(WAL)", // reads go on during a write
		"synchronous(FULL)", // a change is on the disk before Change returns
	); err != nil {
		return nil, err
	}
	if db.read, err = connect(path, readers, "query_only(1)"); err != nil {
		db.write.Close()
		return nil, err
	}
	if err := db.inTx(ctx, upgrade); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

// connect opens a pool of up to size connections and keeps them open. Each
// one starts with the given settings.
func connect(path string, size int, pragmas ...string) (*sql.DB, error) {
	pragmas = append(pragmas,
		// How long to wait for the lock when something outside this store,
		// such as a second server, is writing.
		"busy_timeout(5000)",
		// macOS only writes through to the disk when asked for a full fsync.
		// Reading connections need it too: the last one to close, whichever
		// it is, moves the newest changes into the file.
		"fullfsync(1)",
	)
	options := url.Values{
		"_pragma": pragmas,
		// Take the write lock when a transaction begins, so what it reads
		// cannot go stale before it writes.
		"_txlock": {"immediate"},
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: options.Encode()}
	pool, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(size)
	pool.SetMaxIdleConns(size)
	return pool, nil
}

// Close waits for changes and reads that are still going on.
func (db *DB) Close() error { return errors.Join(db.read.Close(), db.write.Close()) }

// upgrade runs the schema steps a file has not had yet.
func upgrade(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(schema) {
		return fmt.Errorf("the file has version %d, and this program knows versions 0 to %d", version, len(schema))
	}
	for _, step := range schema[version:] {
		if _, err := tx.ExecContext(ctx, step); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(schema)))
	return err
}

// Change moves the unit under key one step on. It calls step with the unit,
// or with nil when the key is new, and saves the unit step returns together
// with a log line that has the detail. When step returns no unit or an error,
// nothing is written. Two changes never run at the same time, so step must be
// quick and must not use the store.
//
// To record something that has already happened, such as a started agent, pass
// a context that a caller who hangs up cannot cancel.
func (db *DB) Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var old *unit.Unit
		row := tx.QueryRowContext(ctx, unitByKey, key.String())
		switch u, err := scanUnit(row); {
		case err == nil:
			old = &u
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		var before unit.Unit
		if old != nil {
			before = *old
		}
		next, detail, err := step(old)
		if err != nil || next == nil {
			return err
		}
		if next.Key != key {
			return fmt.Errorf("change %s: the unit to save has key %s", key, next.Key)
		}
		next.Detail = detail
		if next.Status == before.Status && (next.Status == unit.InputRequired || next.Status == unit.Failed) {
			next.Detail = before.Detail // what it asked or why it failed, until it goes on
		}
		id, err := save(ctx, tx, next)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO log (unit_id, at, status, detail) VALUES (?, ?, ?, ?)",
			id, millis(next.UpdatedAt), string(next.Status), detail)
		if err != nil {
			return err
		}
		return saveReports(ctx, tx, unit.NewReports(before, *next))
	})
}

// Units returns the units that have any of the statuses, ordered by key, or
// every unit when no status is given.
func (db *DB) Units(ctx context.Context, statuses ...unit.Status) ([]unit.Unit, error) {
	text, args := unitsWith(statuses)
	return query(ctx, db.read, scanUnit, text, args...)
}

// Unit returns the unit under key, or nil when there is none.
func (db *DB) Unit(ctx context.Context, key unit.Key) (*unit.Unit, error) {
	u, err := scanUnit(db.read.QueryRowContext(ctx, unitByKey, key.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

// Log returns the newest log lines, oldest first, and at most limit of them.
// The zero key asks for every unit's lines.
func (db *DB) Log(ctx context.Context, key unit.Key, limit int) ([]Entry, error) {
	text, args := newestLines(key, limit)
	return query(ctx, db.read, scanEntry, text, args...)
}

// The queries, apart from the code that runs them, so that a test can ask
// SQLite whether each one uses an index.

const unitByKey = "SELECT " + columns + " FROM units WHERE key = ?"

func unitsWith(statuses []unit.Status) (text string, args []any) {
	where := ""
	if len(statuses) > 0 {
		where = " WHERE status IN (?" + strings.Repeat(", ?", len(statuses)-1) + ")"
	}
	for _, s := range statuses {
		args = append(args, string(s))
	}
	return "SELECT " + columns + " FROM units" + where + " ORDER BY key", args
}

func newestLines(key unit.Key, limit int) (text string, args []any) {
	where := ""
	if key != (unit.Key{}) {
		where, args = "WHERE unit_id = (SELECT id FROM units WHERE key = ?)", append(args, key.String())
	}
	return `
		SELECT newest.at, units.key, newest.status, newest.detail
		FROM (SELECT * FROM log ` + where + ` ORDER BY id DESC LIMIT ?) AS newest
		JOIN units ON units.id = newest.unit_id
		ORDER BY newest.id`, append(args, limit)
}

// columns are a unit's columns, in the order that save and scanUnit use.
const columns = "key, status, priority, unread, routed_to, vessel_version, outputs, trigger_name, triggered_by, triggered_at, queued_at, started_at, updated_at, message, run, branch, given, allowance, note, detail, returned, stands"

// save writes a unit over the one with its key, and returns its id.
func save(ctx context.Context, tx *sql.Tx, u *unit.Unit) (id int64, err error) {
	outputs, err := json.Marshal(u.Outputs)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO units (`+columns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET
		  status = excluded.status, priority = excluded.priority, unread = excluded.unread,
		  routed_to = excluded.routed_to, vessel_version = excluded.vessel_version, outputs = excluded.outputs,
		  trigger_name = excluded.trigger_name, triggered_by = excluded.triggered_by, triggered_at = excluded.triggered_at,
		  queued_at = excluded.queued_at, started_at = excluded.started_at, updated_at = excluded.updated_at,
		  message = excluded.message, run = excluded.run, branch = excluded.branch, given = excluded.given,
		  allowance = excluded.allowance, note = excluded.note, detail = excluded.detail, returned = excluded.returned, stands = excluded.stands
		RETURNING id`,
		u.Key.String(), string(u.Status), int(u.Priority), u.Unread, u.RoutedTo, u.VesselVersion, string(outputs),
		u.TriggerName, u.TriggeredBy, millis(u.TriggeredAt),
		millis(u.QueuedAt), millis(u.StartedAt), millis(u.UpdatedAt), u.Message,
		u.Run, u.Branch, u.Given, u.Allowance, u.Note, u.Detail, u.Returned, u.Stands,
	).Scan(&id)
	return id, err
}

// scanner is one row of a result.
type scanner interface{ Scan(...any) error }

func scanUnit(row scanner) (u unit.Unit, err error) {
	var key, outputs string
	var triggered, queued, started, updated int64
	if err := row.Scan(&key, &u.Status, &u.Priority, &u.Unread, &u.RoutedTo, &u.VesselVersion, &outputs,
		&u.TriggerName, &u.TriggeredBy, &triggered, &queued, &started, &updated, &u.Message, &u.Run, &u.Branch, &u.Given, &u.Allowance, &u.Note, &u.Detail, &u.Returned, &u.Stands); err != nil {
		return u, err
	}
	u.TriggeredAt, u.QueuedAt, u.StartedAt, u.UpdatedAt = fromMillis(triggered), fromMillis(queued), fromMillis(started), fromMillis(updated)
	if u.Key, err = unit.ParseKey(key); err != nil {
		return u, fmt.Errorf("stored unit: %w", err)
	}
	if err := json.Unmarshal([]byte(outputs), &u.Outputs); err != nil {
		return u, fmt.Errorf("stored unit %s: outputs: %w", key, err)
	}
	return u, nil
}

func scanEntry(row scanner) (e Entry, err error) {
	var at int64
	var key string
	if err := row.Scan(&at, &key, &e.Status, &e.Detail); err != nil {
		return e, err
	}
	e.At = fromMillis(at)
	e.Key, err = unit.ParseKey(key)
	return e, err
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// inTx runs do in one transaction: all of it is written, or nothing.
func (db *DB) inTx(ctx context.Context, do func(context.Context, *sql.Tx) error) error {
	tx, err := db.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := do(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// query reads every row of a query with scan.
func query[T any](ctx context.Context, db *sql.DB, scan func(scanner) (T, error), text string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []T{}
	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, rows.Err()
}

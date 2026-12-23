// Package store keeps every unit, and the log of what happened to it, in one
// SQLite file. Only the server opens the file.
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
	"time"

	_ "modernc.org/sqlite" // the SQLite driver, in pure Go

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// schemaVersion is stored in the file. A file with any other version is
// refused instead of being read wrongly.
const schemaVersion = 1

// A unit is stored as its JSON. The columns after it are read from that JSON,
// for people who open the file, and so can never disagree with it.
const schema = `
CREATE TABLE units (
  key      TEXT PRIMARY KEY,
  unit     TEXT NOT NULL,
  status   TEXT AS (json_extract(unit, '$.status')),
  priority TEXT AS (json_extract(unit, '$.priority')),
  message  TEXT AS (json_extract(unit, '$.message'))
);
CREATE TABLE log (
  id     INTEGER PRIMARY KEY,
  at     TEXT NOT NULL,
  key    TEXT NOT NULL,
  status TEXT NOT NULL,
  detail TEXT NOT NULL
);
CREATE INDEX log_by_key ON log (key, id);
`

// Entry is one line of the log: a step a unit took.
type Entry struct {
	At  time.Time `json:"at"`
	Key unit.Key  `json:"key"`
	// Status is the unit's status after the step.
	Status unit.Status `json:"status"`
	// Detail says what happened, such as the question an agent asked.
	Detail string `json:"detail"`
}

// DB is an open store.
type DB struct{ sql *sql.DB }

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
	// Every transaction takes the write lock when it begins, so what it reads
	// cannot go stale before it writes. Another one waits up to five seconds.
	options := url.Values{"_pragma": {"busy_timeout(5000)"}, "_txlock": {"immediate"}}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: options.Encode()}
	conn, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db := &DB{sql: conn}
	if err := db.inTx(ctx, prepare); err != nil {
		conn.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

func (db *DB) Close() error { return db.sql.Close() }

// prepare creates the tables in a new file and checks the version of an
// existing one.
func prepare(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case schemaVersion:
		return nil
	case 0:
		_, err := tx.ExecContext(ctx, schema+fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		return err
	}
	return fmt.Errorf("the file has version %d, and this flume reads version %d", version, schemaVersion)
}

// Change moves the unit under key one step on. It calls step with the unit,
// or with nil when the key is new, and saves the unit step returns together
// with a log line that has the detail. When step returns no unit or an error,
// nothing is written. Two changes never run at the same time.
func (db *DB) Change(ctx context.Context, key unit.Key, step func(old *unit.Unit) (next *unit.Unit, detail string, err error)) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		old, err := find(ctx, tx, key)
		if err != nil {
			return err
		}
		next, detail, err := step(old)
		if err != nil || next == nil {
			return err
		}
		if next.Key != key {
			return fmt.Errorf("change %s: the unit to save has key %s", key, next.Key)
		}
		text, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO units (key, unit) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET unit = excluded.unit`, key.String(), string(text)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO log (at, key, status, detail) VALUES (?, ?, ?, ?)",
			next.UpdatedAt.UTC().Format(time.RFC3339Nano), key.String(), string(next.Status), detail)
		return err
	})
}

// Units returns every unit, ordered by key.
func (db *DB) Units(ctx context.Context) ([]unit.Unit, error) {
	return query(ctx, db.sql, func(rows *sql.Rows) (u unit.Unit, err error) {
		var text string
		if err := rows.Scan(&text); err != nil {
			return u, err
		}
		return u, json.Unmarshal([]byte(text), &u)
	}, "SELECT unit FROM units ORDER BY key")
}

// Log returns the newest log lines, oldest first, and at most limit of them.
// The zero key asks for every unit's lines.
func (db *DB) Log(ctx context.Context, key unit.Key, limit int) ([]Entry, error) {
	where, args := "", []any{limit}
	if key != (unit.Key{}) {
		where, args = "WHERE key = ?", []any{key.String(), limit}
	}
	return query(ctx, db.sql, func(rows *sql.Rows) (e Entry, err error) {
		var at, key string
		if err := rows.Scan(&at, &key, &e.Status, &e.Detail); err != nil {
			return e, err
		}
		if e.Key, err = unit.ParseKey(key); err != nil {
			return e, err
		}
		e.At, err = time.Parse(time.RFC3339Nano, at)
		return e, err
	}, `SELECT at, key, status, detail FROM
	      (SELECT * FROM log `+where+` ORDER BY id DESC LIMIT ?)
	    ORDER BY id`, args...)
}

func find(ctx context.Context, tx *sql.Tx, key unit.Key) (*unit.Unit, error) {
	var text string
	switch err := tx.QueryRowContext(ctx, "SELECT unit FROM units WHERE key = ?", key.String()).Scan(&text); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}
	u := new(unit.Unit)
	if err := json.Unmarshal([]byte(text), u); err != nil {
		return nil, fmt.Errorf("stored unit %s: %w", key, err)
	}
	return u, nil
}

// inTx runs do in one transaction: all of it is written, or nothing.
func (db *DB) inTx(ctx context.Context, do func(context.Context, *sql.Tx) error) error {
	tx, err := db.sql.BeginTx(ctx, nil)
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
func query[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows) (T, error), text string, args ...any) ([]T, error) {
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

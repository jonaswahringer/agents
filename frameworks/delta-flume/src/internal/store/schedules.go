package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Looked is when SaveLooked was last called for a key with this schedule, or
// zero.
func (db *DB) Looked(ctx context.Context, key unit.Key, schedule string) (time.Time, error) {
	var at int64
	err := db.read.QueryRowContext(ctx, "SELECT looked_at FROM schedules WHERE key = ? AND schedule = ?", key.String(), schedule).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return fromMillis(at), err
}

// SaveLooked remembers when the schedule of a unit was last looked at. It
// forgets the schedule that the unit had before.
func (db *DB) SaveLooked(ctx context.Context, key unit.Key, schedule string, at time.Time) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO schedules (key, schedule, looked_at) VALUES (?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET schedule = excluded.schedule, looked_at = excluded.looked_at`,
			key.String(), schedule, millis(at))
		return err
	})
}

// KeepLooked forgets the schedules of all units but these.
func (db *DB) KeepLooked(ctx context.Context, keys []unit.Key) error {
	names := make([]string, len(keys)) // never null
	for i, key := range keys {
		names[i] = key.String()
	}
	list, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM schedules WHERE key NOT IN (SELECT value FROM json_each(?))", string(list))
		return err
	})
}

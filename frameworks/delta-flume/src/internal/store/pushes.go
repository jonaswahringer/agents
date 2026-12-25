package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// AddDevice saves a device, and fails with push.ErrTaken when its name is used.
func (db *DB) AddDevice(ctx context.Context, d push.Device) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, "INSERT INTO devices (name, address, key, tested) VALUES (?, ?, ?, ?) ON CONFLICT (name) DO NOTHING", d.Name, d.Address, d.Key, d.Tested)
		return expectOne(done, err, push.ErrTaken)
	})
}

// Tested marks a device as tested, and clears the marks of what is open there.
func (db *DB) Tested(ctx context.Context, device string) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, "UPDATE devices SET tested = 1 WHERE name = ?", device)
		if err := expectOne(done, err, push.ErrUnknown); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE pushes SET mark = '' WHERE device = ? AND open = 1", device)
		return err
	})
}

// RemoveDevice makes a device get nothing more, and forgets what it got.
func (db *DB) RemoveDevice(ctx context.Context, name string) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, "DELETE FROM devices WHERE name = ?", name)
		if err := expectOne(done, err, push.ErrUnknown); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM pushes WHERE device = ?", name)
		return err
	})
}

// Devices returns every device, ordered by name.
func (db *DB) Devices(ctx context.Context) ([]push.Device, error) {
	return query(ctx, db.read, func(row scanner) (d push.Device, err error) {
		return d, row.Scan(&d.Name, &d.Address, &d.Key, &d.Tested)
	}, "SELECT name, address, key, tested FROM devices ORDER BY name")
}

// keepSent is how long a message is remembered after nothing waits any more.
const keepSent = 30 * 24 * time.Hour

// SaveSent remembers a message in place of the last one about its topic on its
// device. A device that was removed meanwhile has none.
func (db *DB) SaveSent(ctx context.Context, s push.Sent) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO pushes (device, topic, id, about, mark, open, at)
			SELECT name, ?, ?, ?, ?, ?, ? FROM devices WHERE name = ?
			ON CONFLICT (device, topic) DO UPDATE SET id = excluded.id, about = excluded.about, mark = excluded.mark, open = excluded.open, at = excluded.at`,
			s.Topic, s.ID, s.About, s.Mark, s.Open, millis(s.At), s.Device)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM pushes WHERE open = 0 AND at < ?", millis(s.At.Add(-keepSent)))
		return err
	})
}

// AllSent returns the newest message about every topic on every device.
func (db *DB) AllSent(ctx context.Context) ([]push.Sent, error) {
	return query(ctx, db.read, func(row scanner) (s push.Sent, err error) {
		var at int64
		err = row.Scan(&s.Device, &s.Topic, &s.ID, &s.About, &s.Mark, &s.Open, &at)
		s.At = fromMillis(at)
		return s, err
	}, "SELECT device, topic, id, about, mark, open, at FROM pushes")
}

// LandedSince returns the units that landed after a time, ordered by key.
func (db *DB) LandedSince(ctx context.Context, since time.Time) ([]unit.Unit, error) {
	return query(ctx, db.read, scanUnit, landedSince, string(unit.Landed), millis(since))
}

const landedSince = "SELECT " + columns + " FROM units WHERE status = ? AND updated_at > ? ORDER BY key"

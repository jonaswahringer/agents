package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

func saveReports(ctx context.Context, tx *sql.Tx, reports []unit.Report) error {
	for _, r := range reports {
		if _, err := tx.ExecContext(ctx, "INSERT INTO reports ("+reportColumns+") VALUES (?, ?, ?, ?, ?, 0)",
			r.ID, r.Key.String(), r.Message, r.URL, millis(r.At)); err != nil {
			return err
		}
	}
	return nil
}

// UnreadReports returns the reports that nobody has opened, newest first.
func (db *DB) UnreadReports(ctx context.Context) ([]unit.Report, error) {
	return query(ctx, db.read, scanReport, unreadReports)
}

// ReadReports returns the newest reports that someone has opened.
func (db *DB) ReadReports(ctx context.Context, limit int) ([]unit.Report, error) {
	return query(ctx, db.read, scanReport, readReports, limit)
}

// OpenReport marks a report as read, and returns it. It returns nil when there
// is none with the ID.
func (db *DB) OpenReport(ctx context.Context, id string, now time.Time) (*unit.Report, error) {
	var report *unit.Report
	return report, db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		r, err := scanReport(tx.QueryRowContext(ctx, reportByID, id))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		report = &r
		_, err = tx.ExecContext(ctx, "UPDATE reports SET read_at = ? WHERE id = ? AND read_at = 0", millis(now), id)
		return err
	})
}

const (
	reportColumns = "id, key, message, url, at, read_at"
	unreadReports = "SELECT " + reportColumns + " FROM reports WHERE (read_at > 0) = 0 ORDER BY at DESC"
	readReports   = "SELECT " + reportColumns + " FROM reports WHERE (read_at > 0) = 1 ORDER BY at DESC LIMIT ?"
	reportByID    = "SELECT " + reportColumns + " FROM reports WHERE id = ?"
)

func scanReport(row scanner) (r unit.Report, err error) {
	var key string
	var at, read int64
	if err := row.Scan(&r.ID, &key, &r.Message, &r.URL, &at, &read); err != nil {
		return r, err
	}
	r.At, r.ReadAt = fromMillis(at), fromMillis(read)
	r.Key, err = unit.ParseKey(key)
	return r, err
}

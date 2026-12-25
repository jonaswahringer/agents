package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

// AddToken saves a token, and fails with access.ErrTaken when its name is used.
// Only the token of a browser takes the place of its old one, because a browser
// that has lost it cannot say so.
func (db *DB) AddToken(ctx context.Context, t access.Token) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, `
			INSERT INTO tokens (name, kind, hash, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET hash = excluded.hash, created_at = excluded.created_at
			  WHERE kind = excluded.kind AND kind = ?`, t.Name, string(t.Kind), t.Hash, millis(t.CreatedAt), string(access.Browser))
		return expectOne(done, err, access.ErrTaken)
	})
}

// RemoveToken makes a token stop working. It keeps the last device token,
// because nobody could make a new one.
func (db *DB) RemoveToken(ctx context.Context, name string) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		done, err := tx.ExecContext(ctx, "DELETE FROM tokens WHERE name = ?", name)
		if err := expectOne(done, err, access.ErrUnknown); err != nil {
			return err
		}
		var devices int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM tokens WHERE kind = ?", string(access.Device)).Scan(&devices); err != nil {
			return err
		}
		if devices == 0 {
			return access.ErrLast
		}
		return nil
	})
}

// Tokens returns every token, ordered by name.
func (db *DB) Tokens(ctx context.Context) ([]access.Token, error) {
	return query(ctx, db.read, scanToken, "SELECT "+tokenColumns+" FROM tokens ORDER BY name")
}

// Token returns the token whose secret has this hash, or access.ErrUnknown.
func (db *DB) Token(ctx context.Context, hash string) (access.Token, error) {
	t, err := scanToken(db.read.QueryRowContext(ctx, tokenByHash, hash))
	if errors.Is(err, sql.ErrNoRows) {
		err = access.ErrUnknown
	}
	return t, err
}

const (
	tokenColumns = "name, kind, hash, created_at"
	tokenByHash  = "SELECT " + tokenColumns + " FROM tokens WHERE hash = ?"
)

func scanToken(row scanner) (t access.Token, err error) {
	var created int64
	err = row.Scan(&t.Name, &t.Kind, &t.Hash, &created)
	t.CreatedAt = fromMillis(created)
	return t, err
}

// expectOne turns a change that touched no row into the error none.
func expectOne(done sql.Result, err, none error) error {
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return none
}

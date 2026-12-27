package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jonaswahringer/delta-flume/src/internal/project"
)

// AddProject saves a project. Adding the same one again changes nothing, and
// a name that belongs to another repository fails with project.ErrTaken.
func (db *DB) AddProject(ctx context.Context, p project.Project) error {
	return db.inTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var repo string
		err := tx.QueryRowContext(ctx, `
			INSERT INTO projects (name, repo) VALUES (?, ?)
			ON CONFLICT (name) DO UPDATE SET repo = projects.repo
			RETURNING repo`, p.Name, p.Repo).Scan(&repo)
		if err == nil && repo != p.Repo {
			return fmt.Errorf("%w: project %s is already %s", project.ErrTaken, p.Name, repo)
		}
		return err
	})
}

// Projects returns every project, ordered by name.
func (db *DB) Projects(ctx context.Context) ([]project.Project, error) {
	return query(ctx, db.read, func(row scanner) (p project.Project, err error) {
		return p, row.Scan(&p.Name, &p.Repo)
	}, "SELECT name, repo FROM projects ORDER BY name")
}

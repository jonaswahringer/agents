package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
)

// TestTokensAndProjectsStay closes the store in between, and starts from a
// file that a version without them made.
func TestTokensAndProjectsStay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delta-flume.db")
	all := schema
	schema = all[:1]
	db, err := Open(t.Context(), path)
	schema = all
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(t.Context(), path); err != nil {
		t.Fatal(err)
	}

	token, _, _ := access.New("macbook", access.Device, time.UnixMilli(1798000000000))
	tiro := project.Project{Name: "tiro", Repo: "git@example.com:me/tiro.git"}
	if err := errors.Join(db.AddToken(t.Context(), token), db.AddProject(t.Context(), tiro), db.AddProject(t.Context(), tiro)); err != nil {
		t.Fatal(err)
	}
	if err := db.AddToken(t.Context(), token); !errors.Is(err, access.ErrTaken) {
		t.Errorf("the same token name twice: %v", err)
	}
	if err := db.AddProject(t.Context(), project.Project{Name: "tiro", Repo: "other"}); !errors.Is(err, project.ErrTaken) {
		t.Errorf("the same project name for another repository: %v", err)
	}
	db.Close()

	if db, err = Open(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got, err := db.Token(t.Context(), token.Hash); err != nil || !got.CreatedAt.Equal(token.CreatedAt) || got.Name != token.Name || got.Kind != token.Kind {
		t.Errorf("got %+v, %v; want %+v", got, err, token)
	}
	if got, err := db.Projects(t.Context()); err != nil || !reflect.DeepEqual(got, []project.Project{tiro}) {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := db.Token(t.Context(), "other"); !errors.Is(err, access.ErrUnknown) {
		t.Errorf("an unknown token: %v", err)
	}
}

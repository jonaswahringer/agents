package delta

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// two are a vessel that sorts ideas and one that does the work.
type two struct{}

func (two) Check(context.Context, unit.Key) error { return nil }

func (two) Vessels(context.Context) ([]api.Vessel, error) {
	return []api.Vessel{
		{Type: "maintenance@1", Outputs: []string{"pull_request"}, Instances: []api.Instance{{Path: "maintenance/tiro/docs"}}},
		{Type: "triage@1", Outputs: []string{"route"}, Instances: []api.Instance{{Path: "triage/tiro/ideas"}, {Path: "triage/tiro/old", Paused: true}}},
	}, nil
}

func TestTriage(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	intake := &Intake{Store: db, Vessels: two{}, Log: slog.New(slog.DiscardHandler), Now: time.Now}
	triage := &Triage{Intake: intake, Vessels: two{}}
	if desks, err := triage.Desks(t.Context()); err != nil || !slices.Equal(desks, []string{"triage/tiro/ideas"}) {
		t.Errorf("desks: %q, %v", desks, err)
	}
	const text = "Die Übersicht lädt langsam!\nVor allem morgens, wenn alle da sind und niemand Zeit hat."
	key, receipt, err := triage.Idea(t.Context(), "triage/tiro/ideas", text, "iphone")
	if err != nil || receipt.Result != api.Queued || key.String()[:len(key.String())-4] != "triage/tiro/ideas/die-übersicht-lädt-langsam-vor-allem-" {
		t.Errorf("got %s, %+v, %v", key, receipt, err)
	}
	u, err := db.Unit(t.Context(), key)
	if err != nil || u.Message != text || u.TriggeredBy != "iphone" || u.Priority != unit.Normal {
		t.Errorf("the unit is %+v, %v", u, err)
	}
	if _, again, err := triage.Idea(t.Context(), "triage/tiro/ideas", text, "iphone"); err != nil || again.Result != api.Dropped {
		t.Errorf("again: %+v, %v", again, err)
	}
	if other, _, err := triage.Idea(t.Context(), "triage/tiro/ideas", text+" Bitte.", "iphone"); err != nil || other == key {
		t.Errorf("another idea with the same start: %s, %v", other, err)
	}
	for _, wrong := range []struct{ desk, text string }{{"triage/tiro/ideas", " "}, {"", "x"}, {"triage", "x"}, {"maintenance/tiro/docs", "x"}, {"triage/tiro/old", "x"}} {
		if _, _, err := triage.Idea(t.Context(), wrong.desk, wrong.text, "iphone"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: got %v", wrong, err)
		}
	}

	to := unit.Output{Route: unit.Route{Key: unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "docs", Subject: "typo"}, Message: "fix it", Priority: unit.High}}
	routes := &Routes{intake}
	for range 2 {
		if err := routes.Accept(t.Context(), to); err != nil {
			t.Fatal(err)
		}
	}
	if u, err := db.Unit(t.Context(), to.Route.Key); err != nil || u.Message != "fix it" || u.Priority != unit.High || u.TriggerName != Trigger {
		t.Errorf("the work is %+v, %v", u, err)
	}

	// A second idea about the same thing comes before an agent has read the
	// first, and then a scan finds something. None of them may get lost.
	second := to
	second.Route.Message, second.Route.Priority = "and shorten it", unit.Low
	for range 2 {
		if err := routes.Accept(t.Context(), second); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, err := intake.Take(t.Context(), unit.Submission{Key: to.Route.Key, Message: "a dead link", Priority: unit.Low, TriggerName: "scan"}); err != nil {
			t.Fatal(err)
		}
	}
	if u, err := db.Unit(t.Context(), to.Route.Key); err != nil || u.Message != "fix it\n\nAnd also:\n\nand shorten it\n\nAnd also:\n\na dead link" || u.Priority != unit.High {
		t.Errorf("the work is %+v, %v", u, err)
	}
}

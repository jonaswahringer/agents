package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

var now = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// projects knows the instances of one project, tiro.
type projects struct{}

func (projects) Find(_ context.Context, key unit.Key) error {
	switch key.Project {
	case "tiro":
		return nil
	case "offline":
		return errors.New("cannot reach origin")
	}
	return fmt.Errorf("%w project %q", project.ErrUnknown, key.Project)
}

func newServer(t *testing.T) (*store.DB, http.Handler) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "flume.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Server{Store: db, Projects: projects{}, Sender: "me", Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	return db, s.Handler()
}

func post(t *testing.T, h http.Handler, body string) (code int, answer map[string]string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/units", strings.NewReader(body)))
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatalf("%s: the answer %q is not JSON: %v", body, w.Body, err)
	}
	return w.Code, answer
}

func body(message string) string {
	return fmt.Sprintf(`{"key":"maintenance/tiro/dependencies/lodash","message":%q,"priority":"low","trigger_name":"weekly-scan"}`, message)
}

func TestSubmit(t *testing.T) {
	db, h := newServer(t)
	for _, step := range []struct{ message, result string }{
		{"4.17.20", "queued"}, {"4.17.20", "dropped"}, {"4.17.21", "updated"},
	} {
		code, answer := post(t, h, body(step.message))
		if code != http.StatusOK || answer["result"] != step.result || answer["status"] != "queued" {
			t.Errorf("%s: got %d %v, want %s", step.message, code, answer, step.result)
		}
	}

	units, err := db.Units(t.Context())
	if err != nil || len(units) != 1 {
		t.Fatalf("got %d units, %v; want 1", len(units), err)
	}
	want := unit.Submission{
		Key:     unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "lodash"},
		Message: "4.17.21", Priority: unit.Low, TriggerName: "weekly-scan", TriggeredBy: "me", TriggeredAt: now,
	}
	if units[0].Submission != want {
		t.Errorf("stored %+v, want %+v", units[0].Submission, want)
	}
	log, err := db.Log(t.Context(), want.Key, 10)
	if err != nil || len(log) != 2 {
		t.Errorf("a dropped message must leave no line in the log: %v, %v", log, err)
	}
}

func TestSubmitRefuses(t *testing.T) {
	good := body("4.17.21")
	for name, tc := range map[string]struct {
		body string
		code int
		says string
	}{
		"no JSON":           {"lodash", 400, "invalid character"},
		"nothing":           {"", 400, "EOF"},
		"an empty object":   {"{}", 400, "message is empty"},
		"a misspelled name": {strings.Replace(good, "trigger_name", "trigger", 1), 400, `unknown field "trigger"`},
		"two objects":       {good + good, 400, "something after"},
		"a bad key":         {strings.Replace(good, "tiro/", "", 1), 400, "want <vessel>"},
		"a bad priority":    {strings.Replace(good, `"low"`, `"urgent"`, 1), 400, "want low, normal"},
		"too much":          {body(strings.Repeat("x", maxBody)), 400, "too large"},
		"unknown project":   {strings.Replace(good, "tiro", "tyro", 1), 404, `unknown project "tyro"`},
		"a failed check":    {strings.Replace(good, "tiro", "offline", 1), 500, "cannot reach origin"},
	} {
		db, h := newServer(t)
		code, answer := post(t, h, tc.body)
		if code != tc.code || !strings.Contains(answer["error"], tc.says) {
			t.Errorf("%s: got %d %v, want %d and %q", name, code, answer, tc.code, tc.says)
		}
		if units, err := db.Units(t.Context()); err != nil || len(units) != 0 {
			t.Errorf("%s: refused and still stored: %v, %v", name, units, err)
		}
	}
}

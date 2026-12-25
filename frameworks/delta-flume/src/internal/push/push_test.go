package push_test

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// phone is a push service whose devices show the newest message for each ID,
// as real ones do.
type phone struct {
	broken map[string]bool // the devices that nothing gets to
	shown  map[string]map[string]push.Message
	rang   []string // the titles of the loud messages that "iphone" got
	count  int
}

func (p *phone) Check(address string) error {
	if address == "" {
		return push.ErrAddress
	}
	return nil
}

func (p *phone) Send(_ context.Context, to push.Device, m push.Message) error {
	if p.broken[to.Name] {
		return errors.New("broken")
	}
	if p.shown[to.Name] == nil {
		p.shown[to.Name] = map[string]push.Message{}
	}
	p.shown[to.Name][m.ID] = m
	p.count++
	if m.Loud && to.Name == "iphone" {
		p.rang = append(p.rang, m.Title)
	}
	return nil
}

type world struct {
	*testing.T
	db  *store.DB
	now time.Time
	*phone
	pusher *push.Pusher
}

func newWorld(t *testing.T, devices ...string) *world {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := &world{T: t, db: db, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), phone: &phone{broken: map[string]bool{}, shown: map[string]map[string]push.Message{}}}
	w.pusher = &push.Pusher{Store: db, Service: w.phone, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
	for _, name := range devices {
		if _, err := w.pusher.Add(t.Context(), name, "x"); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

var lodash = unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "lodash"}

// step changes the unit, and lets the pusher look.
func (w *world) step(detail string, steps ...func(*unit.Unit) error) {
	w.Helper()
	for _, do := range steps {
		err := w.db.Change(w.Context(), lodash, func(u *unit.Unit) (*unit.Unit, string, error) {
			if u == nil {
				first := unit.New(unit.Submission{Key: lodash, Message: "4.17.21 is out", Priority: unit.Low, TriggerName: "scan"}, w.now)
				u = &first
			}
			return u, detail, do(u)
		})
		if err != nil {
			w.Fatal(err)
		}
	}
	w.look()
}

// look runs one round. Another one right after it must send nothing.
func (w *world) look() {
	w.Helper()
	ctx, cancel := context.WithTimeout(w.Context(), 40*time.Millisecond)
	defer cancel()
	w.pusher.Keep(ctx, 10*time.Millisecond)
}

// shows checks the titles on a device, and that a round more changes nothing.
func (w *world) shows(device string, want ...string) {
	w.Helper()
	var got []string
	for _, m := range w.shown[device] {
		got = append(got, m.Title)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.Errorf("%s shows %q, want %q", device, got, want)
	}
	before := w.count
	w.look()
	if w.count != before {
		w.Errorf("%d messages came twice", w.count-before)
	}
}

func (w *world) one(device string) (m push.Message) {
	for _, m = range w.shown[device] {
	}
	return m
}

func start(at time.Time) func(*unit.Unit) error {
	return func(u *unit.Unit) error { return u.Start("mac", unit.Terms{VesselVersion: 1, Allowance: 60}, at) }
}

func TestAUnitsMessages(t *testing.T) {
	w := newWorld(t, "iphone", "mac")
	at := w.now
	nothing := func(*unit.Unit) error { return nil }
	w.step("first message", nothing, start(at))
	w.shows("iphone")

	w.step("MIT or GPL?", func(u *unit.Unit) error { return u.Ask(at) })
	w.shows("iphone", "Question: lodash (tiro)")
	if m := w.one("mac"); m.Body != "MIT or GPL?" || !m.Loud || strings.Contains(m.ID, "lodash") {
		t.Errorf("the question: %+v", m)
	}
	w.step("answered", func(u *unit.Unit) error { return u.Answer("MIT", at) })
	w.shows("iphone", "Handled: lodash (tiro)")
	w.shows("mac", "Handled: lodash (tiro)")
	if m := w.one("iphone"); m.Loud || m.URL != "" {
		t.Errorf("handled: %+v", m)
	}

	pr := func(u *unit.Unit) error { return u.HandIn("pull_request", "https://pr", true, at) }
	report := func(u *unit.Unit) error { return u.HandIn("report", "https://report", false, at) }
	done := func(u *unit.Unit) error { return u.Done(at) }
	w.step("done", start(at), pr, report, done)
	w.shows("iphone", "Handled: lodash (tiro)") // its checks still run
	w.step("ready", func(u *unit.Unit) error { return u.Present("https://pr", "v1", "", at) })
	w.shows("iphone", "Review: lodash (tiro)")
	if m := w.one("mac"); m.URL != "https://pr" || m.Body != "4.17.21 is out" {
		t.Errorf("the review: %+v", m)
	}
	w.step("a check failed", func(u *unit.Unit) error { return u.Present("https://pr", "v1", "tests fail", at) })
	if m := w.one("mac"); m.Body != "Not in order: tests fail" {
		t.Errorf("a problem: %+v", m)
	}
	w.step("merged", func(u *unit.Unit) error { return u.Accept("https://pr", at) })
	w.shows("mac", "Handled: lodash (tiro)")
	if want := []string{"Question: lodash (tiro)", "Review: lodash (tiro)", "Review: lodash (tiro)"}; !slices.Equal(w.rang, want) {
		t.Errorf("the iphone rang for %q, want %q", w.rang, want)
	}

	// The next message for the key is something new, and it fails twice for the
	// same reason.
	w.step("again", func(u *unit.Unit) error {
		_, err := u.Receive(unit.Submission{Key: lodash, Message: "4.17.22 is out", Priority: unit.Low}, at)
		return err
	}, start(at))
	fail := func(u *unit.Unit) error { return u.Fail(at) }
	w.step("no disk space", fail)
	w.shows("iphone", "Failed: lodash (tiro)", "Handled: lodash (tiro)")
	w.step("retried", func(u *unit.Unit) error { return u.Retry("", at) }, start(at))
	w.shows("iphone", "Handled: lodash (tiro)", "Handled: lodash (tiro)")
	w.step("no disk space", fail)
	w.shows("iphone", "Failed: lodash (tiro)", "Handled: lodash (tiro)")
	if n := len(w.rang); n != 5 {
		t.Errorf("the iphone rang %d times: %q", n, w.rang)
	}
}

func TestReportsAndNothingToDo(t *testing.T) {
	w := newWorld(t, "iphone")
	at := w.now
	w.step("done", start(at), func(u *unit.Unit) error { return u.HandIn("report", "https://report", false, at) }, func(u *unit.Unit) error { return u.Done(at) })
	w.shows("iphone", "New report: lodash (tiro)")
	if m := w.one("iphone"); m.Loud || m.URL != "https://report" {
		t.Errorf("the report: %+v", m)
	}
	again := func(message string) func(*unit.Unit) error {
		return func(u *unit.Unit) error {
			_, err := u.Receive(unit.Submission{Key: lodash, Message: message, Priority: unit.Low}, at)
			return err
		}
	}
	// A report that was not opened yet stays, and nothing to do is no news.
	w.step("nothing to do", again("4.17.22 is out"), start(at), func(u *unit.Unit) error { return u.Done(at) })
	w.shows("iphone", "New report: lodash (tiro)")
	if len(w.rang) > 0 {
		t.Errorf("it rang for %q", w.rang)
	}
}

func TestTrouble(t *testing.T) {
	w := newWorld(t)
	at := w.now
	if err := w.pusher.Test(t.Context()); !errors.Is(err, push.ErrNone) {
		t.Errorf("without a device: %v", err)
	}
	w.step("why?", start(at), func(u *unit.Unit) error { return u.Ask(at) })
	// What waited already gets to the first device.
	if _, err := w.pusher.Add(t.Context(), "iphone", "x"); err != nil {
		t.Fatal(err)
	}
	w.broken["iphone"] = true
	w.look()
	w.broken["iphone"] = false
	w.look()
	w.shows("iphone", "Question: lodash (tiro)")

	// One device that is gone does not make the other one ring again.
	if _, err := w.pusher.Add(t.Context(), "old", "x"); err != nil {
		t.Fatal(err)
	}
	w.broken["old"] = true
	w.step("answered", func(u *unit.Unit) error { return u.Answer("so", at) })
	w.shows("iphone", "Handled: lodash (tiro)")
	if err := w.pusher.Test(t.Context()); err == nil || !strings.Contains(err.Error(), "old: broken") {
		t.Errorf("the test: %v", err)
	}
	if _, err := w.pusher.Add(t.Context(), "old", "x"); !errors.Is(err, push.ErrTaken) {
		t.Errorf("the same name: %v", err)
	}
	if err := w.db.RemoveDevice(t.Context(), "old"); err != nil {
		t.Error(err)
	}
	if err := w.db.RemoveDevice(t.Context(), "old"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("a second time: %v", err)
	}
}

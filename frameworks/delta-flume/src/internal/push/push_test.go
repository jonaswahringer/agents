package push_test

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// phone is a push service whose devices show the newest message for each ID,
// as real ones do.
type phone struct {
	sync.Mutex
	broken map[string]error // the devices that nothing gets to
	refuse string           // the title of a message that is not taken
	hangs  string           // the device that never answers
	loses  bool             // the messages get there, and the answers get lost
	shown  map[string]map[string]push.Message
	rang   []string // the titles of the loud messages that "iphone" got
	count  int
	tries  int
	test   push.Message
}

func (p *phone) Setup(server string, d push.Device) push.Setup {
	return push.Setup{Address: server + "/" + d.Code, Key: d.Key}
}

func (p *phone) Send(ctx context.Context, to push.Device, m push.Message) error {
	if to.Name == p.hangs {
		<-ctx.Done()
		return ctx.Err()
	}
	p.Lock()
	defer p.Unlock()
	p.tries++
	if err := p.broken[to.Name]; err != nil {
		return err
	}
	if m.Title == p.refuse {
		return push.ErrRefused
	}
	if m.ID == "test" {
		p.test = m
		return nil
	}
	if p.shown[to.Name] == nil {
		p.shown[to.Name] = map[string]push.Message{}
	}
	p.shown[to.Name][m.ID] = m
	p.count++
	if m.Loud && to.Name == "iphone" {
		p.rang = append(p.rang, m.Title)
	}
	if p.loses {
		return errors.New("no answer in time")
	}
	return nil
}

// links are the inbox's addresses, once the devices can reach it.
type links struct{ on bool }

func (l *links) Unit(k unit.Key) string  { return l.to("unit/" + k.Subject) }
func (l *links) Report(id string) string { return l.to("report/" + id) }
func (l *links) Home() string            { return l.to("") }

func (l *links) to(path string) string {
	if !l.on {
		return ""
	}
	return "https://inbox/" + path
}

type world struct {
	links *links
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
	w := &world{T: t, db: db, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), phone: &phone{broken: map[string]error{}, shown: map[string]map[string]push.Message{}}}
	w.links = new(links)
	w.pusher = &push.Pusher{Store: db, Service: w.phone, Address: "https://mini", Inbox: w.links, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
	for _, name := range devices {
		w.add(name)
		if err := w.pusher.Test(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// add takes in a device, and its app registers.
func (w *world) add(name string) (key string) {
	w.Helper()
	err := w.pusher.Add(w.Context(), name)
	setup, err2 := w.pusher.Setup(w.Context(), name)
	if err := errors.Join(err, err2); err != nil {
		w.Fatal(err)
	}
	w.register(setup, name)
	return setup.Key
}

func (w *world) register(setup push.Setup, address string) {
	w.Helper()
	if err := w.pusher.Register(w.Context(), strings.TrimPrefix(setup.Address, "https://mini/"), address); err != nil {
		w.Fatal(err)
	}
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
	ctx := w.Context()
	if w.hangs != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Second)
		defer cancel()
	}
	for range 2 {
		if err := w.pusher.Round(ctx); err != nil && ctx.Err() == nil {
			w.Error(err)
		}
	}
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
	w.step("ready", func(u *unit.Unit) error { return u.Present("https://pr", "v1", "", false, at) })
	w.shows("iphone", "Review: lodash (tiro)")
	if m := w.one("mac"); m.URL != "https://pr" || m.Body != "4.17.21 is out" {
		t.Errorf("the review: %+v", m)
	}
	w.step("a check failed", func(u *unit.Unit) error { return u.Present("https://pr", "v1", "tests fail", false, at) })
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
	unread, err := w.db.UnreadReports(t.Context())
	if err != nil || len(unread) != 1 {
		t.Fatalf("got %+v, %v", unread, err)
	}
	if _, err := w.db.OpenReport(t.Context(), unread[0].ID, at); err != nil {
		t.Fatal(err)
	}
	w.look()
	w.shows("iphone", "Handled: lodash (tiro)")
	if len(w.rang) > 0 {
		t.Errorf("it rang for %q", w.rang)
	}
}

// TestAComputerWasLetIn: every device hears of it once, also one that was away.
func TestAComputerWasLetIn(t *testing.T) {
	w := newWorld(t, "iphone", "ipad")
	w.links.on = true
	letIn := func(name string, kind access.Kind, at time.Time) {
		t.Helper()
		if err := w.db.AddToken(t.Context(), access.Token{Name: name, Kind: kind, CreatedAt: at, Hash: name}); err != nil {
			t.Fatal(err)
		}
	}
	letIn("mini", access.Device, w.now) // the server's own
	letIn("scan", access.Script, w.now)
	w.shows("iphone")
	letIn("studio", access.Device, w.now.Add(time.Minute))
	w.now = w.now.Add(25 * time.Hour) // no device was there to hear of it
	w.shows("iphone")

	w.broken["ipad"] = errors.New("away")
	letIn("macbook", access.Device, w.now)
	w.look()
	w.shows("iphone", "macbook was let in")
	if m := w.one("iphone"); !m.Loud || m.URL != "https://inbox/" || !strings.Contains(m.Body, "token remove --name macbook") {
		t.Errorf("the message: %+v", m)
	}
	delete(w.broken, "ipad")
	w.now = w.now.Add(2 * time.Minute)
	w.look()
	w.shows("ipad", "macbook was let in")

	// It stays as it is, whatever comes later.
	if err := w.db.RemoveToken(t.Context(), "macbook"); err != nil {
		t.Fatal(err)
	}
	count := w.count
	w.look()
	w.now = w.now.Add(25 * time.Hour)
	w.look()
	if w.count != count {
		t.Errorf("it was told again: %d messages, then %d", count, w.count)
	}
	w.shows("iphone", "macbook was let in")
}

func TestLinksToTheInbox(t *testing.T) {
	w := newWorld(t, "iphone")
	w.links.on = true
	at := w.now
	w.step("why?", start(at), func(u *unit.Unit) error { return u.Ask(at) })
	if m := w.one("iphone"); m.URL != "https://inbox/unit/lodash" {
		t.Errorf("a question: %+v", m)
	}
	if err := w.pusher.Test(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if m := w.test; m.URL != "https://inbox/" {
		t.Errorf("the test: %+v", m)
	}
}

func TestAnotherVersionWhileOneWaits(t *testing.T) {
	w := newWorld(t, "iphone")
	at := w.now
	pr := func(url string) func(*unit.Unit) error {
		return func(u *unit.Unit) error { return u.HandIn("pull_request", url, true, at) }
	}
	present := func(url, version string) func(*unit.Unit) error {
		return func(u *unit.Unit) error { return u.Present(url, version, "", false, at) }
	}
	w.step("two", start(at), pr("https://1"), pr("https://2"), func(u *unit.Unit) error { return u.Done(at) }, present("https://1", "a"), present("https://2", "a"))
	w.shows("iphone", "Review: lodash (tiro)")
	w.step("one is merged", func(u *unit.Unit) error { return u.Accept("https://1", at) })
	w.shows("iphone", "Review: lodash (tiro)")
	if len(w.rang) != 1 {
		t.Errorf("the rest is no news, and it rang for %q", w.rang)
	}
	w.step("a new version", func(u *unit.Unit) error { return u.Withdraw("https://2", at) })
	w.shows("iphone", "Checks run again: lodash (tiro)")
	w.step("ready", present("https://2", "b"))
	w.shows("iphone", "Review: lodash (tiro)")
	if len(w.rang) != 2 {
		t.Errorf("it rang for %q", w.rang)
	}
	w.step("another one", func(u *unit.Unit) error { return u.Withdraw("https://2", at) })
	w.step("merged over there", func(u *unit.Unit) error { return u.Accept("https://2", at) })
	w.shows("iphone", "Handled: lodash (tiro)")
}

func TestTheBrokenOneOfTwoIsTurnedDown(t *testing.T) {
	w := newWorld(t, "iphone")
	at := w.now
	w.step("two", start(at),
		func(u *unit.Unit) error { return u.HandIn("pull_request", "https://1", true, at) },
		func(u *unit.Unit) error { return u.HandIn("pull_request", "https://2", true, at) },
		func(u *unit.Unit) error { return u.Done(at) },
		func(u *unit.Unit) error { return u.Present("https://1", "a", "", false, at) },
		func(u *unit.Unit) error { return u.Present("https://2", "a", "tests fail", false, at) })
	before := len(w.rang)
	w.step("turned down", func(u *unit.Unit) error { return u.TurnDown("https://2", at) })
	if len(w.rang) != before {
		t.Errorf("the other one is no news, and it rang for %q", w.rang)
	}
}

func TestDevicesAreOnTheirOwn(t *testing.T) {
	w := newWorld(t)
	at := w.now
	if err := w.pusher.Test(t.Context(), ""); !errors.Is(err, push.ErrNone) {
		t.Errorf("without a device: %v", err)
	}
	w.step("why?", start(at), func(u *unit.Unit) error { return u.Ask(at) })
	// A device whose key is not set yet could not read anything.
	one := w.add("iphone")
	w.look()
	w.shows("iphone")
	if err := w.pusher.Test(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	w.look()
	w.shows("iphone", "Question: lodash (tiro)")

	// A second device gets what waits, and the first one hears nothing.
	if two := w.add("mac"); two == one || len(two) != 32 {
		t.Errorf("the keys are %q and %q", one, two)
	}
	w.broken["mac"] = errors.New("broken")
	if err := w.pusher.Test(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "mac: broken") {
		t.Errorf("the test: %v", err)
	}
	w.broken["mac"] = nil
	w.look()
	before := len(w.rang)
	if err := w.pusher.Test(t.Context(), "mac"); err != nil {
		t.Fatal(err)
	}
	w.look()
	w.shows("mac", "Question: lodash (tiro)")
	if w.one("mac").ID == w.one("iphone").ID {
		t.Error("the ID tells that both got the same")
	}

	// One that hangs does not hold up the other one.
	w.hangs = "mac"
	w.step("answered", func(u *unit.Unit) error { return u.Answer("so", at) })
	w.hangs = ""
	if m := w.one("iphone"); m.Title != "Handled: lodash (tiro)" {
		t.Errorf("the iphone shows %q", m.Title)
	}
	w.look()
	w.shows("mac", "Handled: lodash (tiro)")
	if len(w.rang) != before {
		t.Errorf("the iphone rang for %q", w.rang)
	}

	if err := w.pusher.Test(t.Context(), "watch"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("an unknown device: %v", err)
	}
	if err := w.db.RemoveDevice(t.Context(), "mac"); err != nil {
		t.Error(err)
	}
	if err := w.db.RemoveDevice(t.Context(), "mac"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("a second time: %v", err)
	}
	sent, err := w.db.AllSent(t.Context())
	if err != nil || len(sent) != 1 || sent[0].Device != "iphone" {
		t.Errorf("a removed device is remembered: %+v, %v", sent, err)
	}
}

func TestWhatDoesNotGetThere(t *testing.T) {
	w := newWorld(t, "iphone")
	at := w.now
	w.broken["iphone"] = errors.New("away")
	before := w.tries
	w.step("why?", start(at), func(u *unit.Unit) error { return u.Ask(at) })
	w.look()
	if n := w.tries - before; n != 1 {
		t.Errorf("tried %d times within a minute", n)
	}
	w.broken["iphone"] = nil
	w.now = w.now.Add(time.Minute)
	w.look()
	w.shows("iphone", "Question: lodash (tiro)")

	// A message that the service does not take keeps no other one back.
	w.refuse = "Handled: lodash (tiro)"
	w.step("answered", func(u *unit.Unit) error { return u.Answer("so", at) })
	w.now = w.now.Add(time.Minute)
	other := unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "axios"}
	err := w.db.Change(t.Context(), other, func(*unit.Unit) (*unit.Unit, string, error) {
		u := unit.New(unit.Submission{Key: other, Message: "x", Priority: unit.Low, TriggerName: "scan"}, at)
		return &u, "which one?", errors.Join(start(at)(&u), u.Ask(at))
	})
	if err != nil {
		t.Fatal(err)
	}
	w.look()
	w.shows("iphone", "Question: axios (tiro)", "Question: lodash (tiro)")
	w.refuse = ""
	w.now = w.now.Add(time.Minute)
	w.look()
	w.shows("iphone", "Handled: lodash (tiro)", "Question: axios (tiro)")
}

func TestLostAnswers(t *testing.T) {
	for name, meanwhile := range map[string]func(w *world) (want string){
		"it is sent again": func(w *world) string { return "Question: lodash (tiro)" },
		"it is answered first": func(w *world) string {
			w.step("answered", func(u *unit.Unit) error { return u.Answer("so", w.now) })
			return "Handled: lodash (tiro)"
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, "iphone")
			w.loses = true
			w.step("why?", start(w.now), func(u *unit.Unit) error { return u.Ask(w.now) })
			w.loses = false
			want := meanwhile(w)
			// The server has started again since, and knows only what is saved.
			w.pusher = &push.Pusher{Store: w.db, Service: w.phone, Address: "https://mini", Inbox: w.links, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
			w.look()
			w.shows("iphone", want)
		})
	}
}

// TestLostAnswerToAnotherMessage: the device had one already, and what it shows
// after the lost one is not what the server knows of.
func TestLostAnswerToAnotherMessage(t *testing.T) {
	w := newWorld(t, "iphone")
	at := w.now
	present := func(url, version string) func(*unit.Unit) error {
		return func(u *unit.Unit) error { return u.Present(url, version, "", false, at) }
	}
	withdraw := func(u *unit.Unit) error { return u.Withdraw("https://2", at) }
	lost := func(steps ...func(*unit.Unit) error) {
		w.loses = true
		w.step("the answer gets lost", steps...)
		w.loses = false
		w.pusher = &push.Pusher{Store: w.db, Service: w.phone, Address: "https://mini", Inbox: w.links, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
	}
	w.step("two", start(at),
		func(u *unit.Unit) error { return u.HandIn("pull_request", "https://1", true, at) },
		func(u *unit.Unit) error { return u.HandIn("pull_request", "https://2", true, at) },
		func(u *unit.Unit) error { return u.Done(at) }, present("https://1", "a"), present("https://2", "a"))
	w.step("a new version", withdraw)
	lost(present("https://2", "b"))
	w.step("a newer version", withdraw)
	w.shows("iphone", "Checks run again: lodash (tiro)")
	w.step("ready", present("https://2", "c"))
	lost(withdraw)
	w.step("merged over there", func(u *unit.Unit) error { return u.Accept("https://2", at) })
	w.shows("iphone", "Review: lodash (tiro)")
}

// forgetful is a store that cannot save what was sent.
type forgetful struct {
	*store.DB
	broken bool
}

func (f *forgetful) SaveSent(ctx context.Context, s push.Sent) error {
	if f.broken && s.Mark != "" {
		return errors.New("the disk is full")
	}
	return f.DB.SaveSent(ctx, s)
}

func TestSavingFails(t *testing.T) {
	w := newWorld(t, "iphone")
	disk := &forgetful{w.db, true}
	w.pusher.Store = disk
	w.step("why?", start(w.now), func(u *unit.Unit) error { return u.Ask(w.now) })
	w.shows("iphone", "Question: lodash (tiro)")
	disk.broken = false
	w.look()
	if sent, err := w.db.AllSent(t.Context()); err != nil || len(sent) != 1 || len(w.rang) != 1 {
		t.Errorf("saved %+v, %v; it rang for %q", sent, err, w.rang)
	}
}

func TestSettingUp(t *testing.T) {
	w := newWorld(t)
	setup := func() push.Setup {
		t.Helper()
		s, err := w.pusher.Setup(t.Context(), "iphone")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	add := func(name string) error { return w.pusher.Add(t.Context(), name) }
	if _, err := w.pusher.Setup(t.Context(), "iphone"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("before it was added: %v", err)
	}
	if err := add("My iPhone"); err == nil {
		t.Error("it takes any name")
	}
	if err := add("iphone"); err != nil {
		t.Fatal(err)
	}
	first := setup()
	if first.Connected || first.Tested || len(first.Key) != 32 || len(first.Address) < 30 {
		t.Errorf("after adding it: %+v", first)
	}
	if err := w.pusher.Test(t.Context(), "iphone"); !errors.Is(err, push.ErrNotYet) || w.tries > 0 {
		t.Errorf("a test before its app has registered: %v", err)
	}
	// Going back to the page must not change the key that the app has.
	if err := add("iphone"); err != nil {
		t.Errorf("a second time: %v", err)
	}
	if again := setup(); again.Key != first.Key || again.Address != first.Address {
		t.Errorf("a second time: %+v, first %+v", again, first)
	}
	if err := w.pusher.Register(t.Context(), "guessed", "x"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("an unknown code: %v", err)
	}
	w.register(first, "x")
	if s := setup(); !s.Connected || s.Tested {
		t.Errorf("after registering: %+v", s)
	}
	if err := w.pusher.Test(t.Context(), "iphone"); err != nil || !setup().Tested {
		t.Errorf("the test: %v", err)
	}
	w.pusher.Address = ""
	if err := add("mac"); !errors.Is(err, push.ErrAway) {
		t.Errorf("a server that no device can reach: %v", err)
	}
}

// Apple takes an address away when the app is removed, and the app gets a new
// one when it is back.
func TestTheAppIsGone(t *testing.T) {
	w := newWorld(t, "iphone")
	setup, err := w.pusher.Setup(t.Context(), "iphone")
	if err != nil {
		t.Fatal(err)
	}
	w.broken["iphone"] = push.ErrGone
	at := w.now
	w.step("why?", start(at), func(u *unit.Unit) error { return u.Ask(at) })
	w.broken["iphone"] = nil
	before := w.tries
	w.now = w.now.Add(time.Hour)
	w.look()
	if w.tries != before {
		t.Error("it goes on sending to an address that is gone")
	}
	w.register(setup, "y")
	w.look()
	w.shows("iphone", "Question: lodash (tiro)")

	// Hearing late that the old address is gone does not harm the new one.
	devices, err := w.db.Devices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	old := devices[0]
	old.Address = "x"
	if err := w.db.Gone(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if devices, _ := w.db.Devices(t.Context()); devices[0].Address != "y" {
		t.Errorf("the address is %q", devices[0].Address)
	}
}

// A second browser on the same device sets it up under another name. The app
// there can have only one key.
func TestOneDeviceUnderTwoNames(t *testing.T) {
	w := newWorld(t)
	set := func(name, address string) push.Setup {
		t.Helper()
		err := w.pusher.Add(t.Context(), name)
		setup, err2 := w.pusher.Setup(t.Context(), name)
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		w.register(setup, address)
		return setup
	}
	code := func(s push.Setup) string { return strings.TrimPrefix(s.Address, "https://mini/") }
	names := func(want ...string) {
		t.Helper()
		devices, err := w.db.Devices(t.Context())
		var got []string
		for _, d := range devices {
			got = append(got, d.Name)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("the devices are %q, want %q, %v", got, want, err)
		}
	}
	first := set("macbook", "mac")
	set("iphone", "phone")
	second := set("macbook-work", "mac")
	names("iphone", "macbook-work")
	// The app still has the first one's address, and registers with it.
	if err := w.pusher.Register(t.Context(), code(first), "mac"); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("the first name: %v", err)
	}
	if err := w.pusher.Knows(t.Context(), code(first)); !errors.Is(err, push.ErrUnknown) {
		t.Errorf("the first name is known: %v", err)
	}
	if err := errors.Join(w.pusher.Knows(t.Context(), code(second)), w.pusher.Register(t.Context(), code(second), "mac")); err != nil {
		t.Error(err)
	}
	names("iphone", "macbook-work")
}

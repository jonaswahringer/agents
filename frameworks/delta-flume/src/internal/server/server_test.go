package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/delta"
	"github.com/jonaswahringer/delta-flume/src/internal/flume"
	"github.com/jonaswahringer/delta-flume/src/internal/inbox"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
	"github.com/jonaswahringer/delta-flume/vessels"
)

var now = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// projects knows the instances of one project, tiro.
type projects struct{}

func (projects) Find(_ context.Context, key unit.Key) (i vessel.Instance, err error) {
	i.Vessel = vessel.Ref{Type: "maintenance", Version: 1}
	switch key.Project {
	case "tiro":
		return i, nil
	case "ahead":
		i.Vessel.Version = 99
		return i, nil
	case "broken":
		return i, project.ErrInstance
	case "offline":
		return i, errors.New("cannot reach origin")
	}
	return i, fmt.Errorf("%w project %q", project.ErrUnknown, key.Project)
}

func (p projects) Instance(ctx context.Context, key unit.Key) (vessel.Instance, error) {
	return p.Find(ctx, key)
}

func (projects) Add(_ context.Context, p project.Project) error {
	if p.Name == "tiro" {
		return project.ErrTaken
	}
	return nil
}

func (projects) Instances(context.Context) ([]project.Instance, error) { return nil, nil }

func (projects) List(context.Context) ([]project.Project, error) {
	return []project.Project{{Name: "tiro", Repo: "x"}}, nil
}

// pushes gets every message to its device.
type pushes struct{}

func (pushes) Setup(string, push.Device) push.Setup                  { return push.Setup{} }
func (pushes) Send(context.Context, push.Device, push.Message) error { return nil }

// caller is someone who calls the server with a token of one kind.
type caller struct {
	t      *testing.T
	h      http.Handler
	secret string
}

// newServer returns a server's store, and a caller of every kind. Each one's
// token has the name of its kind.
func newServer(t *testing.T) (*store.DB, map[access.Kind]caller) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "delta-flume.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	log, clock := slog.New(slog.DiscardHandler), func() time.Time { return now }
	s := &Server{Store: db, Projects: projects{}, Log: log, Now: clock, Flume: flume.New(flume.Config{
		Store: db, Projects: projects{}, Types: vessels.Files, Log: log, Now: clock,
	})}
	s.Intake = &delta.Intake{Store: db, Vessels: s.Flume, Log: log, Now: clock}
	s.Joins = &join.Requests{Store: db, Log: log, Now: clock}
	s.Inbox = &inbox.Inbox{Flume: s.Flume, Store: db, Joins: s.Joins, Address: "http://mini:7420", Log: log, Now: clock}
	s.Push = &push.Pusher{Store: db, Service: pushes{}, Address: "http://mini:7420", Inbox: s.Inbox, Log: log, Now: clock}
	s.Inbox.Messages, s.App = s.Push, http.NotFoundHandler()
	if err := db.AddDevice(t.Context(), push.Device{Name: "iphone", Code: "secret", Address: "x", Key: "secret"}); err != nil {
		t.Fatal(err)
	}
	callers := map[access.Kind]caller{"": {t, s.Handler(), ""}}
	for _, kind := range []access.Kind{access.Device, access.Script, access.Node, access.Browser} {
		token, secret, err := access.New(string(kind), kind, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AddToken(t.Context(), token); err != nil {
			t.Fatal(err)
		}
		callers[kind] = caller{t, s.Handler(), secret}
	}
	return db, callers
}

// call makes one request and returns the answer's code and its JSON.
func (c caller) call(method, path, body string) (code int, answer any) {
	c.t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(c.t.Context(), method, path, strings.NewReader(body))
	if c.secret != "" {
		r.Header.Set("Authorization", "Bearer "+c.secret)
	}
	c.h.ServeHTTP(w, r)
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		c.t.Fatalf("%s %s: the answer %q is not JSON: %v", method, path, w.Body, err)
	}
	return w.Code, answer
}

func field(answer any, name string) string {
	object, _ := answer.(map[string]any)
	text, _ := object[name].(string)
	return text
}

func body(message string) string {
	return fmt.Sprintf(`{"key":"maintenance/tiro/dependencies/lodash","message":%q,"priority":"low","trigger_name":"weekly-scan"}`, message)
}

func TestTrigger(t *testing.T) {
	db, callers := newServer(t)
	for _, step := range []struct{ message, result string }{
		{"4.17.20", "queued"}, {"4.17.20", "dropped"}, {"4.17.21", "updated"},
	} {
		code, answer := callers[access.Script].call("POST", "/triggers", body(step.message))
		if code != http.StatusOK || field(answer, "result") != step.result || field(answer, "status") != "queued" {
			t.Errorf("%s: got %d %v, want %s", step.message, code, answer, step.result)
		}
	}

	units, err := db.Units(t.Context())
	if err != nil || len(units) != 1 {
		t.Fatalf("got %d units, %v; want 1", len(units), err)
	}
	want := unit.Submission{
		Key:     unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "lodash"},
		Message: "4.17.21", Priority: unit.Low, TriggerName: "weekly-scan", TriggeredBy: "script", TriggeredAt: now,
	}
	if units[0].Submission != want {
		t.Errorf("stored %+v, want %+v", units[0].Submission, want)
	}
	log, err := db.Log(t.Context(), want.Key, 10)
	if err != nil || len(log) != 2 {
		t.Errorf("a dropped message must leave no line in the log: %v, %v", log, err)
	}
}

func TestTriggerRefuses(t *testing.T) {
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
		"a broken instance": {strings.Replace(good, "tiro", "broken", 1), 400, "invalid vessel instance"},
		"no such version":   {strings.Replace(good, "tiro", "ahead", 1), 400, "no such vessel type: maintenance@99"},
		"a failed check":    {strings.Replace(good, "tiro", "offline", 1), 500, "cannot reach origin"},
	} {
		db, callers := newServer(t)
		code, answer := callers[access.Device].call("POST", "/triggers", tc.body)
		if code != tc.code || !strings.Contains(field(answer, "error"), tc.says) {
			t.Errorf("%s: got %d %v, want %d and %q", name, code, answer, tc.code, tc.says)
		}
		if units, err := db.Units(t.Context()); err != nil || len(units) != 0 {
			t.Errorf("%s: refused and still stored: %v, %v", name, units, err)
		}
	}
}

// TestWhoMayDoWhat tries every path with every kind of token. A path that is
// missing here is a mistake: see the last check.
func TestWhoMayDoWhat(t *testing.T) {
	const device, script, node = access.Device, access.Script, access.Node
	paths := []struct {
		method, path, body string
		allowed            []access.Kind
	}{
		{"GET", "/me", "", []access.Kind{device, script, node}},
		{"GET", "/version", "", []access.Kind{device, script, node}},
		{"POST", "/triggers", body("x"), []access.Kind{device, script}},
		{"GET", "/units", "", []access.Kind{device}},
		{"POST", "/units/retry", `{"key":"maintenance/tiro/dependencies/failed","note":""}`, []access.Kind{device}},
		{"POST", "/nodes/sync", `{"capacity":1,"has":[],"ended":[]}`, []access.Kind{node}},
		{"POST", "/units/done", `{"key":"maintenance/tiro/dependencies/running","run":1}`, []access.Kind{node}},
		{"POST", "/units/ask", `{"key":"maintenance/tiro/dependencies/running","run":1,"question":"x"}`, []access.Kind{node}},
		{"POST", "/units/output", `{"key":"maintenance/tiro/dependencies/running","run":1,"kind":"report","url":"https://example.com/x"}`, []access.Kind{node}},
		{"GET", "/vessels", "", []access.Kind{node}},
		{"GET", "/projects", "", []access.Kind{device}},
		{"POST", "/projects", `{"name":"new","repo":"x"}`, []access.Kind{device}},
		{"GET", "/tokens", "", []access.Kind{device}},
		{"POST", "/tokens", `{"name":"new","kind":"node"}`, []access.Kind{device}},
		{"DELETE", "/tokens/script", "", []access.Kind{device}},
		{"GET", "/push/devices", "", []access.Kind{device}},
		{"DELETE", "/push/devices/iphone", "", []access.Kind{device}},
		{"POST", "/push/test", `{"name":""}`, []access.Kind{device}},
		{"POST", "/invites", `{"name":"ipad"}`, []access.Kind{device}},
	}
	for _, p := range paths {
		for kind := range map[access.Kind]bool{"": true, device: true, script: true, node: true, access.Browser: true} {
			want := http.StatusForbidden
			switch {
			case kind == "":
				want = http.StatusUnauthorized
			case slices.Contains(p.allowed, kind):
				want = http.StatusOK
			}
			db, callers := newServer(t)
			twoUnits(t, db)
			if code, answer := callers[kind].call(p.method, p.path, p.body); code != want {
				t.Errorf("%s %s as %q: got %d %v, want %d", p.method, p.path, kind, code, answer, want)
			}
		}
	}
	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(source), "s.only("); n != len(paths) {
		t.Errorf("the server has %d paths, and this test tries %d", n, len(paths))
	}
}

// twoUnits stores a unit that failed and one that runs on the node.
func twoUnits(t *testing.T, db *store.DB) {
	t.Helper()
	for _, subject := range []string{"failed", "running"} {
		u := unit.New(unit.Submission{
			Key:     unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject},
			Message: "x", Priority: unit.Low, TriggerName: "x", TriggeredBy: "x", TriggeredAt: now,
		}, now)
		err := u.Start(string(access.Node), unit.Terms{VesselVersion: 1}, now)
		if subject == "failed" {
			err = errors.Join(err, u.Fail(now))
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Change(t.Context(), u.Key, func(*unit.Unit) (*unit.Unit, string, error) { return &u, "", nil }); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAUnitFromTriggerToNode is one unit's way through the API.
func TestAUnitFromTriggerToNode(t *testing.T) {
	_, callers := newServer(t)
	device, node := callers[access.Device], callers[access.Node]
	device.call("POST", "/triggers", body("4.17.21"))
	list := func(path, want string) {
		t.Helper()
		_, answer := device.call("GET", path, "")
		all, _ := answer.([]any)
		if len(all) != 1 || field(all[0], "status") != want || field(all[0], "key") != "maintenance/tiro/dependencies/lodash" {
			t.Errorf("%s: got %v, want %s", path, answer, want)
		}
	}
	list("/units", "queued")
	code, answer := node.call("POST", "/nodes/sync", `{"capacity":2,"has":["linux"],"ended":[]}`)
	plan, _ := answer.(map[string]any)
	work, _ := plan["work"].([]any)
	if left, _ := plan["unfinished"].([]any); len(left) != 1 {
		t.Errorf("the branches that must stay: got %v", plan["unfinished"])
	}
	if code != http.StatusOK || len(work) != 1 || !strings.Contains(field(work[0], "task"), "4.17.21") {
		t.Fatalf("got %d %v", code, answer)
	}
	list("/units", "running")
	node.call("POST", "/nodes/sync", `{"capacity":2,"has":[],"ended":[{"key":"maintenance/tiro/dependencies/lodash","run":1,"reason":"it crashed"}]}`)
	list("/units?all=1", "failed")
	retry := `{"key":"maintenance/tiro/dependencies/lodash","note":"again"}`
	if code, answer := device.call("POST", "/units/retry", retry); code != http.StatusOK {
		t.Errorf("retry: got %d %v", code, answer)
	}
	if code, _ := device.call("POST", "/units/retry", retry); code != http.StatusConflict {
		t.Errorf("a second retry: got %d, want a conflict", code)
	}
	if code, _ := device.call("POST", "/units/retry", strings.Replace(retry, "lodash", "never", 1)); code != http.StatusNotFound {
		t.Errorf("no such unit: got %d", code)
	}
}

func TestTokens(t *testing.T) {
	db, callers := newServer(t)
	device := callers[access.Device]

	code, answer := device.call("POST", "/tokens", `{"name":"macbook","kind":"device"}`)
	macbook := caller{t, device.h, field(answer, "secret")}
	if code != http.StatusOK || macbook.secret == "" {
		t.Fatalf("got %d %v", code, answer)
	}
	if _, me := macbook.call("GET", "/me", ""); field(me, "name") != "macbook" || field(me, "kind") != "device" {
		t.Errorf("the new token is %v", me)
	}
	if _, all := device.call("GET", "/tokens", ""); strings.Contains(fmt.Sprint(all), access.Hash(macbook.secret)) || len(all.([]any)) != 5 {
		t.Errorf("the list is %v, want 5 tokens and no hashes", all)
	}
	for body, want := range map[string]int{
		`{"name":"macbook","kind":"script"}`: http.StatusConflict,
		`{"name":"Mac Book","kind":"node"}`:  http.StatusBadRequest,
		`{"name":"x","kind":"admin"}`:        http.StatusBadRequest,
		`{"name":"x"}`:                       http.StatusBadRequest,
		`{"name":"x","kind":"browser"}`:      http.StatusBadRequest, // only an invite makes one
	} {
		if code, answer := device.call("POST", "/tokens", body); code != want {
			t.Errorf("%s: got %d %v, want %d", body, code, answer, want)
		}
	}

	// A removed token stops at once, and the last device cannot be removed.
	for _, step := range []struct {
		name string
		want int
	}{{"device", 200}, {"device", 404}, {"macbook", 409}} {
		if code, answer := macbook.call("DELETE", "/tokens/"+step.name, ""); code != step.want {
			t.Errorf("remove %s: got %d %v, want %d", step.name, code, answer, step.want)
		}
	}
	if code, _ := device.call("GET", "/me", ""); code != http.StatusUnauthorized {
		t.Errorf("a removed token still works: %d", code)
	}
	if _, err := db.Token(t.Context(), access.Hash(macbook.secret)); err != nil {
		t.Errorf("the refused removal removed it: %v", err)
	}
}

// TestInvite: a device makes the link, and the inbox behind it takes it.
func TestInvite(t *testing.T) {
	_, callers := newServer(t)
	code, answer := callers[access.Device].call("POST", "/invites", `{"name":""}`)
	path, full := strings.CutPrefix(field(answer, "link"), "http://mini:7420") // where the user's devices are
	if code != http.StatusOK || !full || !strings.HasPrefix(path, "/inbox/connect/") {
		t.Fatalf("got %d %v", code, answer)
	}
	if code, answer := callers[access.Device].call("POST", "/invites", `{"name":"My iPad"}`); code != http.StatusBadRequest {
		t.Errorf("a bad name: got %d %v", code, answer)
	}
	w := httptest.NewRecorder()
	callers[""].h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "POST", path, nil))
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Errorf("using it: got %d %v", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	callers[""].h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/", nil))
	if w.Header().Get("Location") != "/inbox/" {
		t.Errorf("the start page: got %v", w.Header())
	}
}

func TestAddProjectTwice(t *testing.T) {
	_, callers := newServer(t)
	if code, answer := callers[access.Device].call("POST", "/projects", `{"name":"tiro","repo":"y"}`); code != http.StatusConflict {
		t.Errorf("got %d %v", code, answer)
	}
}

func TestPushDevices(t *testing.T) {
	_, callers := newServer(t)
	device := callers[access.Device]
	// Nothing that is secret comes out.
	if _, answer := device.call("GET", "/push/devices", ""); fmt.Sprint(answer) != "[iphone]" {
		t.Errorf("devices: %v", answer)
	}
	if code, _ := device.call("DELETE", "/push/devices/watch", ""); code != http.StatusNotFound {
		t.Errorf("an unknown device: got %d", code)
	}
}

// TestAskingToJoin: anyone on the network may ask, and gets nothing else by it.
func TestAskingToJoin(t *testing.T) {
	_, callers := newServer(t)
	stranger := callers[""]
	if code, _ := stranger.call("POST", "/join", `{"name":"macbook"}`); code != http.StatusUnauthorized {
		t.Errorf("without a secret: %d", code)
	}
	stranger.secret = "dfl_device_short"
	if code, _ := stranger.call("POST", "/join", `{"name":"macbook"}`); code != http.StatusUnauthorized {
		t.Errorf("with a secret that is easy to guess: %d", code)
	}
	stranger.secret = access.NewSecret(access.Device)
	if code, answer := stranger.call("POST", "/join", `{"name":"My Mac"}`); code != http.StatusBadRequest {
		t.Errorf("with a name that no token can have: %d %v", code, answer)
	}
	code, answer := stranger.call("POST", "/join", `{"name":"macbook"}`)
	if link := field(answer, "link"); code != http.StatusOK || !strings.HasPrefix(link, "http://mini:7420/inbox/join/") {
		t.Errorf("asking: %d %v", code, answer)
	}
	if code, answer := stranger.call("GET", "/join", ""); code != http.StatusOK || field(answer, "state") != "waiting" {
		t.Errorf("before the user decides: %d %v", code, answer)
	}
	if code, _ := stranger.call("GET", "/me", ""); code != http.StatusUnauthorized {
		t.Errorf("it is let in without the user: %d", code)
	}
}

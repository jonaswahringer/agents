package inbox

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/flume"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// decisions writes down what the user decided.
type decisions struct {
	units []api.Unit
	made  []string
	err   error
}

func (d *decisions) Units(context.Context, ...unit.Status) ([]api.Unit, error) { return d.units, nil }

func (d *decisions) add(what string, s flume.Seen, text, by string) error {
	d.made = append(d.made, strings.TrimSpace(strings.Join([]string{what, s.Key.Subject, s.URL, s.Version, text, "by", by}, " ")))
	return d.err
}

func (d *decisions) Answer(_ context.Context, s flume.Seen, text, by string) error {
	return d.add("answer", s, text, by)
}
func (d *decisions) Revise(_ context.Context, s flume.Seen, note, by string) error {
	return d.add("revise", s, note, by)
}
func (d *decisions) Accept(_ context.Context, s flume.Seen, by string) error {
	return d.add("accept", s, "", by)
}
func (d *decisions) TurnDown(_ context.Context, s flume.Seen, by string) error {
	return d.add("turn down", s, "", by)
}
func (d *decisions) Drop(_ context.Context, s flume.Seen, by string) error {
	return d.add("drop", s, "", by)
}
func (d *decisions) TryAgain(_ context.Context, s flume.Seen, note, by string) error {
	return d.add("retry", s, note, by)
}

// desks takes ideas, and has had "old" before.
type desks struct {
	names []string
	took  []string
}

func (d *desks) Desks(context.Context) ([]string, error) { return d.names, nil }

func (d *desks) Idea(_ context.Context, desk, text, by string) (key unit.Key, receipt api.Receipt, err error) {
	d.took = append(d.took, desk+": "+text+" by "+by)
	switch text {
	case "":
		return key, receipt, errors.New("the message is empty")
	case "old":
		return unit.Key{Subject: "old-1"}, api.Receipt{Result: api.Dropped, Status: unit.InReview}, nil
	}
	return key, receipt, nil
}

// phone is the messages of one device.
type phone struct {
	setup *push.Setup
	name  string
	err   error
}

func (p *phone) Setup(_ context.Context, name string) (push.Setup, error) {
	if p.name = name; p.setup == nil {
		return push.Setup{}, push.ErrUnknown
	}
	return *p.setup, nil
}

func (p *phone) Add(_ context.Context, name string) error {
	if p.err != nil {
		return p.err
	}
	p.setup = &push.Setup{App: "Bark", Link: "bark://addServer?address=https%3A%2F%2Fmini", Address: "https://mini", Where: "Push Encryption", Settings: []push.Setting{{Name: "Mode", Value: "GCM"}}, Key: "secretkey"}
	return nil
}

func (p *phone) Test(context.Context, string) error { return p.err }

func (p *phone) Remove(context.Context, string) error {
	p.setup = nil
	return p.err
}

type world struct {
	*testing.T
	desks desks
	*decisions
	phone   phone
	db      *store.DB
	inbox   *Inbox
	now     time.Time
	cookies []*http.Cookie
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	w := &world{T: t, db: db, decisions: new(decisions), now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)}
	joins := &join.Requests{Store: db, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
	w.inbox = &Inbox{Joins: joins, Flume: w.decisions, Triage: &w.desks, Messages: &w.phone, Store: db, Address: "http://mini:7420", Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return w.now }}
	return w
}

// call is a browser on the page of the inbox, unless a header says otherwise.
func (w *world) call(method, path string, form url.Values, headers ...string) (code int, page string, header http.Header) {
	w.Helper()
	r := httptest.NewRequestWithContext(w.Context(), method, "http://mini:7420"+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://mini:7420")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	for _, c := range w.cookies {
		r.AddCookie(c)
	}
	answer := httptest.NewRecorder()
	w.inbox.Handler().ServeHTTP(answer, r)
	return answer.Code, answer.Body.String(), answer.Header()
}

// connect lets the test's browser in.
func (w *world) connect(device string) {
	w.Helper()
	path := strings.TrimPrefix(w.inbox.Invite(device), "http://mini:7420")
	code, _, header := w.call("POST", path, nil)
	answer := http.Response{Header: header}
	if w.cookies = answer.Cookies(); code != http.StatusSeeOther || len(w.cookies) != 1 {
		w.Fatalf("connecting: %d %v", code, header)
	}
}

func one(subject string, status unit.Status, outputs ...unit.Output) api.Unit {
	return api.Unit{Unit: unit.Unit{
		Submission: unit.Submission{Key: unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: subject}, Message: "about " + subject, Priority: unit.Low},
		Status:     status, Run: 3, Outputs: outputs, Detail: "detail of " + subject,
	}}
}

func TestTheWayIn(t *testing.T) {
	w := newWorld(t)
	w.units = []api.Unit{one("lodash", unit.InputRequired)}
	if code, page, _ := w.call("GET", "/inbox/", nil); code != http.StatusUnauthorized || strings.Contains(page, "lodash") {
		t.Errorf("a stranger: %d\n%s", code, page)
	}
	for _, path := range []string{"answer", "revise", "accept", "turn-down", "retry", "drop"} {
		if code, _, _ := w.call("POST", "/inbox/"+path, form("lodash")); code != http.StatusUnauthorized {
			t.Errorf("a stranger may %s: %d", path, code)
		}
	}
	if len(w.made) > 0 {
		t.Errorf("a stranger decided: %v", w.made)
	}

	link := strings.TrimPrefix(w.inbox.Invite("iphone"), "http://mini:7420")
	for range 2 { // an app opens it for a preview, and then the user does
		if code, page, _ := w.call("GET", link, nil); code != http.StatusOK || !strings.Contains(page, "iphone-browser") || !strings.Contains(page, `<path d="M4 4h1v1h-1z`) {
			t.Errorf("the link: %d\n%s", code, page)
		}
	}
	if code, _, _ := w.call("POST", link, nil, "Origin", "http://evil.example"); code != http.StatusForbidden {
		t.Errorf("another page uses the link: %d", code)
	}
	code, _, header := w.call("POST", link, nil)
	answer := http.Response{Header: header}
	w.cookies = answer.Cookies()
	if c := w.cookies[0]; code != http.StatusSeeOther || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/inbox/" || c.Secure {
		t.Errorf("got %d %+v", code, c)
	}
	if code, page, _ := w.call("GET", "/inbox/", nil); code != http.StatusOK || !strings.Contains(page, "lodash") {
		t.Errorf("after connecting: %d\n%s", code, page)
	}
	if code, _, _ := w.call("POST", link, nil); code != http.StatusGone {
		t.Errorf("the link works twice: %d", code)
	}
	link = strings.TrimPrefix(w.inbox.Invite("iphone"), "http://mini:7420")
	w.now = w.now.Add(inviteLasts + time.Second)
	if code, _, _ := w.call("GET", link, nil); code != http.StatusGone {
		t.Errorf("an old link: %d", code)
	}

	// Connecting again takes the place of the first time.
	old := w.cookies
	w.connect("iphone")
	if all, err := w.db.Tokens(t.Context()); err != nil || len(all) != 1 || all[0].Name != "iphone-browser" {
		t.Errorf("the tokens are %+v, %v", all, err)
	}
	w.cookies = old
	if code, _, _ := w.call("GET", "/inbox/", nil); code != http.StatusUnauthorized {
		t.Errorf("the old cookie: %d", code)
	}

	// No other token opens the inbox.
	token, secret, err := access.New("macbook", access.Device, w.now)
	if err := errors.Join(err, w.db.AddToken(t.Context(), token)); err != nil {
		t.Fatal(err)
	}
	w.cookies = []*http.Cookie{{Name: cookie, Value: secret}}
	if code, _, _ := w.call("GET", "/inbox/", nil); code != http.StatusUnauthorized {
		t.Errorf("a device's token as a cookie: %d", code)
	}
}

func form(subject string, more ...string) url.Values {
	f := url.Values{"key": {"maintenance/tiro/dependencies/" + subject}, "run": {"3"}}
	for i := 0; i < len(more); i += 2 {
		f.Set(more[i], more[i+1])
	}
	return f
}

func TestDeciding(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	for _, tc := range []struct {
		path string
		form url.Values
		want string
	}{
		{"answer", form("a", "text", " MIT\r\nplease "), "answer a   MIT\nplease by iphone-browser"},
		{"revise", form("a", "text", "shorter"), "revise a   shorter by iphone-browser"},
		{"accept", form("a", "url", "https://pr", "version", "v1"), "accept a https://pr v1  by iphone-browser"},
		{"turn-down", form("a", "url", "https://pr", "version", "v1"), "turn down a https://pr v1  by iphone-browser"},
		{"retry", form("a", "text", ""), "retry a    by iphone-browser"},
		{"drop", form("a"), "drop a    by iphone-browser"},
	} {
		w.made = nil
		code, _, header := w.call("POST", "/inbox/"+tc.path, tc.form)
		if code != http.StatusSeeOther || header.Get("Location") != "/inbox/" || len(w.made) != 1 || w.made[0] != tc.want {
			t.Errorf("%s: got %d %q, want %q", tc.path, code, w.made, tc.want)
		}
	}

	w.made = nil
	if code, _, _ := w.call("POST", "/inbox/accept", form("a"), "Origin", "http://mini:9999"); code != http.StatusForbidden || len(w.made) > 0 {
		t.Errorf("a page on another port of this machine: %d %v", code, w.made)
	}
	if code, page, _ := w.call("POST", "/inbox/answer", url.Values{"text": {"my long answer"}}); code != http.StatusBadRequest || !strings.Contains(page, "my long answer") || len(w.made) > 0 {
		t.Errorf("a form without a unit: %d %v", code, w.made)
	}
	for err, want := range map[error]int{flume.ErrChanged: http.StatusConflict, errors.New("gh is broken"): http.StatusBadGateway} {
		w.err = err
		w.units = []api.Unit{one("a", unit.InputRequired)}
		if code, page, _ := w.call("POST", "/inbox/answer", form("a", "text", "my long answer")); code != want || !strings.Contains(page, "<strong>about a:</strong>") || !strings.Contains(page, err.Error()) || !strings.Contains(page, "my long answer") {
			t.Errorf("%v: got %d\n%s", err, code, page)
		}
	}
}

func TestThePage(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	_, page, _ := w.call("GET", "/inbox/", nil)
	if !strings.Contains(page, "Nothing waits for you") {
		t.Errorf("an empty inbox:\n%s", page)
	}
	state := func() string { _, now, _ := w.call("GET", "/inbox/now", nil); return now }
	empty := state()
	if len(empty) != 64 || !strings.Contains(page, `data-state="`+empty+`"`) {
		t.Errorf("the page does not know its state %q:\n%s", empty, page)
	}
	pr := func(ready bool, problem string) unit.Output {
		return unit.Output{Kind: "pull_request", URL: "https://pr", Decision: unit.Waiting, Ready: ready, Problem: problem, Version: "0123456789abcdef"}
	}
	evil := one("evil", unit.InputRequired, unit.Output{Kind: "report", URL: "javascript:alert(1)", Decision: unit.NotNeeded})
	evil.Detail = `<script>alert(1)</script></article><form action="https://evil">`
	urgent := one("urgent", unit.Failed, pr(true, ""))
	urgent.Priority = unit.Critical
	running := one("running", unit.Running)
	running.Waits = "nothing heard from mac"
	w.units = []api.Unit{evil, urgent, one("good", unit.InReview, pr(true, "")), one("broken", unit.InReview, pr(true, "lint failed")), one("early", unit.InReview, pr(false, "")), running}
	if state() == empty {
		t.Error("an open page cannot tell that it is old")
	}
	_, page, header := w.call("GET", "/inbox/", nil)
	for _, want := range []string{
		"<title>(4) Inbox</title>", "&lt;script&gt;alert(1)", "detail of urgent", ">Merge anyway<", ">Merge<", "Drop it, and turn down what it handed in", ">Drop it</button>", "lint failed", "nothing heard from mac",
		"<h2>about good</h2>", `<details class="card">`, `name="version" value="0123456789abcdef"`, "version 0123456<", `id="maintenance/tiro/dependencies/good"`, "Open the pull request",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("%q is missing", want)
		}
	}
	for _, never := range []string{"No checks ran", "<script>alert", `action="https://evil"`, `href="javascript:`, `id="maintenance/tiro/dependencies/early"`} {
		if strings.Contains(page, never) {
			t.Errorf("the page has %q", never)
		}
	}
	untested := pr(true, "")
	untested.Unchecked = true
	before := state()
	w.units = []api.Unit{one("good", unit.InReview, untested)}
	if _, page, _ := w.call("GET", "/inbox/", nil); !strings.Contains(page, "No checks ran on it.") || state() == before {
		t.Errorf("it does not say that nothing was tested:\n%s", page)
	}
	if !strings.Contains(header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("the headers are %v", header)
	}
	if t.Failed() {
		t.Log(page)
	}
}

func TestTheNewestIsFirst(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	at := func(subject string, p unit.Priority, ago time.Duration) api.Unit {
		u := one(subject, unit.Failed)
		u.Priority, u.UpdatedAt = p, w.now.Add(-ago)
		return u
	}
	w.units = []api.Unit{at("oldest", unit.Critical, 3*time.Hour), at("newest", unit.Normal, 0), at("middle", unit.High, time.Hour)}
	_, page, _ := w.call("GET", "/inbox/", nil)
	newest, middle, oldest := strings.Index(page, "tiro/dependencies/newest\"><details"), strings.Index(page, "tiro/dependencies/middle\"><details"), strings.Index(page, "tiro/dependencies/oldest\"><details")
	if newest < 0 || newest > middle || middle > oldest {
		t.Errorf("the newest is not first: %d, %d, %d", newest, middle, oldest)
	}
	if !strings.Contains(page[middle:oldest], "high priority") || !strings.Contains(page[oldest:], "critical priority") || strings.Contains(page[:middle], "priority") {
		t.Errorf("the page does not say what is urgent:\n%s", page)
	}
}

func TestReports(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	u := one("flood", unit.Running).Unit
	u.Outputs = []unit.Output{{Kind: "report", URL: "https://reports/flood", Decision: unit.NotNeeded}}
	u.Given = "how high can it get?"
	for _, step := range []func() error{func() error { return nil }, func() error { return u.Done(w.now) }} {
		if err := w.db.Change(t.Context(), u.Key, func(*unit.Unit) (*unit.Unit, string, error) { return &u, "", step() }); err != nil {
			t.Fatal(err)
		}
	}
	unread, err := w.db.UnreadReports(t.Context())
	if err != nil || len(unread) != 1 {
		t.Fatalf("got %+v, %v", unread, err)
	}
	if _, page, _ := w.call("GET", "/inbox/", nil); !strings.Contains(page, "New reports") || !strings.Contains(page, "how high can it get?") {
		t.Errorf("the page:\n%s", page)
	}
	path := strings.TrimPrefix(w.inbox.Report(unread[0].ID), "http://mini:7420")
	if code, _, header := w.call("GET", path, nil); code != http.StatusSeeOther || header.Get("Location") != "https://reports/flood" {
		t.Errorf("opening it: %d %v", code, header)
	}
	if _, page, _ := w.call("GET", "/inbox/", nil); strings.Contains(page, "New reports") || !strings.Contains(page, "Reports you have read") {
		t.Errorf("after reading:\n%s", page)
	}
	if code, _, _ := w.call("GET", "/inbox/reports/none", nil); code != http.StatusNotFound {
		t.Errorf("one that is not there: %d", code)
	}
}

func TestLinks(t *testing.T) {
	i := &Inbox{Address: "https://mini", Now: time.Now}
	key := unit.Key{Vessel: "research", Project: "tiro", Instance: "web", Subject: "a b"}
	if got := i.Unit(key); got != "https://mini/inbox/#research/tiro/web/a%20b" {
		t.Errorf("got %s", got)
	}
	i.Address = ""
	if i.Unit(key) != "" || i.Report("x") != "" || i.Invite("iphone") != "" {
		t.Error("it links to a place that nobody can reach")
	}
}

func TestIdeas(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	if _, page, _ := w.call("GET", Path, nil); strings.Contains(page, "A new idea") {
		t.Error("nobody takes ideas, and the box is there")
	}
	w.desks.names = []string{"triage/tiro/ideas"}
	if _, page, _ := w.call("GET", Path, nil); !strings.Contains(page, "A new idea") || !strings.Contains(page, `value="triage/tiro/ideas"`) || strings.Contains(page, "<select") {
		t.Error("the box is not there")
	}
	w.desks.names = append(w.desks.names, "triage/other/ideas")
	if _, page, _ := w.call("GET", Path, nil); !strings.Contains(page, "<option>triage/other/ideas</option>") {
		t.Error("nothing to choose from")
	}
	for text, want := range map[string]struct {
		code int
		says string
	}{
		"make it faster": {http.StatusSeeOther, ""},
		"old":            {http.StatusConflict, "before, and it is in review"},
		"":               {http.StatusBadGateway, "the message is empty"},
	} {
		code, page, _ := w.call("POST", Path+"idea", url.Values{"desk": {"triage/tiro/ideas"}, "text": {text}})
		if code != want.code || !strings.Contains(page, want.says) {
			t.Errorf("%q: got %d, want %d and %q", text, code, want.code, want.says)
		}
	}
	if len(w.desks.took) != 3 || !slices.Contains(w.desks.took, "triage/tiro/ideas: make it faster by iphone-browser") {
		t.Errorf("took %q", w.desks.took)
	}
	w.cookies = nil
	if code, _, _ := w.call("POST", Path+"idea", url.Values{"desk": {"triage/tiro/ideas"}, "text": {"x"}}); code == http.StatusSeeOther || len(w.desks.took) != 3 {
		t.Errorf("a stranger's idea: %d", code)
	}
}

func TestARoute(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	w.units = []api.Unit{one("faster", unit.InReview, unit.Output{Kind: "route", URL: "route:x", Decision: unit.Waiting, Ready: true, Route: unit.Route{
		Key: unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "docs", Subject: "typo"}, Priority: unit.High, Message: "fix <b>it</b>",
	}})}
	_, page, _ := w.call("GET", Path, nil)
	for _, want := range []string{"maintenance/tiro/docs/typo", "priority high", "fix &lt;b&gt;it&lt;/b&gt;", `value="route:x"`, "Accept"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q is not on the page", want)
		}
	}
	if strings.Contains(page, "Open the") {
		t.Error("there is nothing to open")
	}
}

func TestMessagesOnThisDevice(t *testing.T) {
	w := newWorld(t)
	if code, _, _ := w.call("POST", "/inbox/messages", nil); code != http.StatusUnauthorized || w.phone.setup != nil {
		t.Errorf("a stranger: %d", code)
	}
	connect := func() string {
		t.Helper()
		_, _, header := w.call("POST", strings.TrimPrefix(w.inbox.Invite("iphone"), "http://mini:7420"), nil)
		answer := http.Response{Header: header}
		w.cookies = answer.Cookies()
		return header.Get("Location")
	}
	if to := connect(); to != "/inbox/messages" {
		t.Errorf("a new device comes to %q", to)
	}
	shows := func(method, path string, want int, has ...string) {
		t.Helper()
		code, page, _ := w.call(method, path, nil)
		if code != want {
			t.Errorf("%s %s: got %d, want %d", method, path, code, want)
		}
		for _, text := range has {
			if !strings.Contains(page, text) {
				t.Errorf("%s %s: no %q in\n%s", method, path, text, page)
			}
		}
	}
	shows("GET", "/inbox/messages", http.StatusOK, "Turn on notifications", "Skip for now")
	w.phone.err = push.ErrAway
	shows("POST", "/inbox/messages", http.StatusConflict, "start it with --url")
	w.phone.err = nil
	shows("POST", "/inbox/messages", http.StatusSeeOther)
	if w.phone.name != "iphone" {
		t.Errorf("it is set up as %q", w.phone.name)
	}
	shows("GET", "/inbox/messages", http.StatusOK, `href="bark://addServer?address=https%3A%2F%2Fmini"`, `value="secretkey"`, "GCM", "data-waits")
	w.phone.err = push.ErrNotYet
	shows("POST", "/inbox/messages/test", http.StatusBadGateway, "has not connected yet", `value="secretkey"`)
	w.phone.err = nil
	w.phone.setup.Connected = true
	code, _, header := w.call("POST", "/inbox/messages/test", nil)
	if code != http.StatusSeeOther || header.Get("Location") != "/inbox/messages?sent" {
		t.Errorf("the test: %d %v", code, header)
	}
	shows("GET", "/inbox/messages?sent", http.StatusOK, "It works", "Bark is connected")
	if code, _, _ := w.call("POST", "/inbox/messages/test", nil, "Origin", "http://evil.example"); code != http.StatusForbidden {
		t.Errorf("another page sends a test: %d", code)
	}
	w.phone.setup.Tested = true
	if to := connect(); to != "/inbox/" {
		t.Errorf("a device that gets messages comes to %q", to)
	}
	// Apple says that the app is gone, for example from an old phone.
	w.phone.setup.Connected = false
	if to := connect(); to != "/inbox/messages" {
		t.Errorf("a device without its app comes to %q", to)
	}
	shows("POST", "/inbox/messages/stop", http.StatusSeeOther)
	shows("GET", "/inbox/messages", http.StatusOK, "Turn on notifications")
}

func TestLettingAComputerIn(t *testing.T) {
	w := newWorld(t)
	joins := w.inbox.Joins.(*join.Requests)
	ask := func(hash string) string {
		one, err := joins.Ask(t.Context(), "macbook", hash)
		if err != nil {
			t.Fatal(err)
		}
		return JoinPath(one.ID)
	}
	state := func(hash string, want join.State) {
		t.Helper()
		if got, err := joins.State(t.Context(), hash); err != nil || got != want {
			t.Errorf("%s is %q, %v, want %q", hash, got, err, want)
		}
	}
	first := ask("first")
	if code, page, _ := w.call("GET", first, nil); code != http.StatusUnauthorized || strings.Contains(page, "macbook") {
		t.Errorf("a stranger sees the request: %d\n%s", code, page)
	}
	if code, _, _ := w.call("POST", first+"/allow", nil); code != http.StatusUnauthorized {
		t.Errorf("a stranger may allow: %d", code)
	}
	w.connect("iphone")
	if code, _, _ := w.call("POST", first+"/allow", nil, "Origin", "http://evil.example"); code != http.StatusForbidden {
		t.Errorf("another website may allow: %d", code)
	}
	state("first", join.Waiting)
	if code, page, _ := w.call("POST", first+"/allow", nil); code != http.StatusOK || !strings.Contains(page, "macbook is connected") {
		t.Errorf("allowing: %d\n%s", code, page)
	}
	state("first", join.Allowed)
	if code, page, _ := w.call("POST", first+"/allow", nil); code != http.StatusGone || !strings.Contains(page, "has ended") {
		t.Errorf("allowing twice: %d\n%s", code, page)
	}

	second := ask("second")
	w.now = w.now.Add(10*time.Minute + time.Second)
	if code, _, _ := w.call("GET", second, nil); code != http.StatusGone {
		t.Errorf("after ten minutes: %d", code)
	}
	state("second", join.Ended)

	// Its name was given away while it waited.
	third := ask("third")
	if err := w.db.AddToken(t.Context(), access.Token{Name: "macbook-2", Kind: access.Device, Hash: "x"}); err != nil {
		t.Fatal(err)
	}
	if code, page, _ := w.call("POST", third+"/allow", nil); code != http.StatusConflict || !strings.Contains(page, "name is taken") {
		t.Errorf("a name that is taken by now: %d\n%s", code, page)
	}
}

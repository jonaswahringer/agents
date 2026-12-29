package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/store"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// world is a server's machine and a repository with one vessel instance.
type world struct {
	t                     *testing.T
	home, origin, address string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	script := `
set -e
git init -q -b main origin && cd origin
mkdir -p .delta-flume/vessels/maintenance && printf -- '---\nvessel: maintenance@1\nstatus: active\n---\nKeep packages new.\n' > .delta-flume/vessels/maintenance/dependencies.md
git add . && git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qm x`
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return &world{t, filepath.Join(dir, "home"), filepath.Join(dir, "origin"), freeAddress(t)}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// start runs the server until stop is called, and waits until it is ready.
func (w *world) start(flags ...string) (stop func()) {
	w.t.Helper()
	w.t.Setenv("DELTA_FLUME_HOME", w.home)
	ctx, cancel := context.WithCancel(w.t.Context())
	done := make(chan error, 1)
	lines, log := io.Pipe()
	go func() {
		err := run(ctx, whole, append([]string{"serve", "--listen", w.address}, flags...), nil, io.Discard, log)
		log.Close()
		done <- err
	}()
	serving := make(chan bool, 1)
	go func() {
		for line := bufio.NewScanner(lines); line.Scan(); {
			if strings.Contains(line.Text(), "msg=serving") {
				serving <- true
			}
		}
	}()
	select {
	case <-serving:
	case err := <-done:
		w.t.Fatalf("the server ended: %v", err)
	case <-time.After(10 * time.Second):
		w.t.Fatal("the server does not start")
	}
	return func() {
		w.t.Helper()
		cancel()
		if err := <-done; err != nil {
			w.t.Errorf("the server stopped with %v", err)
		}
	}
}

// on runs a command line on the machine that has this home. The line's first
// word is the name the program is called by.
func (w *world) on(home, stdin, line string, args ...string) (string, error) {
	w.t.Helper()
	w.t.Setenv("DELTA_FLUME_HOME", home)
	words := append(strings.Fields(line), args...)
	var out bytes.Buffer
	err := run(w.t.Context(), words[0], words[1:], strings.NewReader(stdin), &out, io.Discard)
	return out.String(), err
}

func (w *world) must(home, stdin, line string, args ...string) string {
	w.t.Helper()
	out, err := w.on(home, stdin, line, args...)
	if err != nil {
		w.t.Fatalf("%s: %v", line, err)
	}
	return out
}

func (w *world) fails(home, says, stdin, line string, args ...string) {
	w.t.Helper()
	if out, err := w.on(home, stdin, line, args...); err == nil || !strings.Contains(err.Error(), says) {
		w.t.Errorf("%s: printed %q and returned %v, want %q", line, out, err, says)
	}
}

const lodash = "trigger --key maintenance/tiro/dependencies/lodash --priority low --trigger-name manual --message"

func TestFromFirstStartToATriggerFromAnotherMachine(t *testing.T) {
	w := newWorld(t)
	server, laptop := w.home, filepath.Join(t.TempDir(), "laptop")
	w.fails(server, "not connected", "", "delta "+lodash, "one")

	stop := w.start()
	w.fails(server, "already running", "", "delta-flume serve --listen "+w.address)
	if info, err := os.Stat(filepath.Join(server, "connection.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("only the owner may read the token: %v, %v", info, err)
	}
	w.fails(server, `unknown project "tiro"`, "", "delta "+lodash, "one")
	w.must(server, "", "delta-flume project add --name tiro --repo", w.origin)
	if got := w.must(server, "", "dfl project list"); got != "tiro  "+w.origin+"\n" {
		t.Errorf("projects: %q", got)
	}
	if got := w.must(server, "", "delta "+lodash, "one"); got != "queued maintenance/tiro/dependencies/lodash\n" {
		t.Errorf("first trigger: %q", got)
	}

	// The laptop connects with a token of its own.
	w.fails(laptop, "does not know this token", "wrong\n", "dfl connect --with-token --server http://"+w.address)
	w.fails(laptop, "no token", "", "dfl connect --with-token --server http://"+w.address)
	w.fails(laptop, "not connected", "", "dfl token list")
	secret := w.must(server, "", "dfl token create --name laptop --kind device")
	if got := w.must(laptop, secret, "dfl connect --with-token --server http://"+w.address); !strings.Contains(got, "as laptop (device)") {
		t.Errorf("connect: %q", got)
	}
	if got := w.must(laptop, "", "dfl "+lodash, "two"); got != "updated maintenance/tiro/dependencies/lodash\n" {
		t.Errorf("a trigger from the laptop: %q", got)
	}
	if got := w.must(laptop, "", "flume queue"); !strings.Contains(got, "queued  low  maintenance/tiro/dependencies/lodash  0m  no node is there") {
		t.Errorf("queue: %q", got)
	}
	w.fails(laptop, "cannot retry a unit that is queued", "", "flume retry --key maintenance/tiro/dependencies/lodash")
	stop()
	w.fails(laptop, "not running on", "", "dfl "+lodash, "two")

	// The server's own connection follows it to a new address.
	w.address = freeAddress(t)
	defer w.start()()
	if got := w.must(server, "", "delta "+lodash, "two"); got != "dropped maintenance/tiro/dependencies/lodash\n" {
		t.Errorf("after a restart: %q", got)
	}

	// A script needs no home, and can only hand in work.
	script := w.must(server, "", "dfl token create --name scan --kind script")
	t.Setenv("DELTA_FLUME_SERVER", "http://"+w.address)
	w.fails(laptop, "set both", "", "delta "+lodash, "two")
	t.Setenv("DELTA_FLUME_TOKEN", strings.TrimSpace(script))
	w.must(laptop, "", "delta "+lodash, "three")
	w.fails(laptop, "not allowed", "", "dfl token list")
	os.Unsetenv("DELTA_FLUME_SERVER")
	os.Unsetenv("DELTA_FLUME_TOKEN")

	w.must(server, "", "dfl token remove --name laptop")
	if got := w.must(server, "", "dfl token list"); strings.Contains(got, "laptop") || !strings.Contains(got, "scan") {
		t.Errorf("tokens: %q", got)
	}
}

func TestServeKeepsAConnectionToAnotherServer(t *testing.T) {
	w := newWorld(t)
	t.Setenv("DELTA_FLUME_HOME", w.home)
	other := connection{"http://100.64.0.9:7420", "dfl_device_x"}
	if err := writeConnection(home(w.home).connectionFile(), other); err != nil {
		t.Fatal(err)
	}
	w.fails(w.home, "is connected to http://100.64.0.9:7420", "", "dfl serve --listen "+w.address)
	if got, err := readConnection(home(w.home).connectionFile()); err != nil || got != other {
		t.Errorf("the connection is now %v, %v", got, err)
	}
}

// TestLostTokens is about the ways to end up without a token that works.
func TestLostTokens(t *testing.T) {
	w := newWorld(t)
	file := home(w.home).connectionFile()
	w.start()()
	first, err := readConnection(home(w.home).connectionFile())
	if err != nil {
		t.Fatal(err)
	}

	// The file is gone: the next start makes another token.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	stop := w.start()
	if got := w.must(w.home, "", "dfl token list"); strings.Count(got, "device") != 2 || !strings.Contains(got, machineName()+"-2 ") {
		t.Errorf("tokens: %q", got)
	}
	stop()

	// The first start ended before the server had stored the token.
	if err := os.RemoveAll(filepath.Join(w.home, "server")); err != nil {
		t.Fatal(err)
	}
	if err := writeConnection(home(w.home).connectionFile(), first); err != nil {
		t.Fatal(err)
	}
	defer w.start()()
	if got := w.must(w.home, "", "dfl token list"); strings.Count(got, "device") != 1 {
		t.Errorf("tokens: %q", got)
	}
}

// phone is a browser and the Bark app on one device.
type phone struct {
	*testing.T
	browser http.Client
	server  string
}

// page opens or sends to a page, and returns what it says.
func (p *phone) page(method, path string) string {
	p.Helper()
	r, _ := http.NewRequestWithContext(p.Context(), method, p.server+path, nil)
	r.Header.Set("Origin", p.server)
	answer, err := p.browser.Do(r)
	if err != nil {
		p.Fatal(err)
	}
	defer answer.Body.Close()
	body, _ := io.ReadAll(answer.Body)
	return html.UnescapeString(string(body))
}

// TestPushDevices sets up a phone as a person does, up to Apple.
func TestPushDevices(t *testing.T) {
	w := newWorld(t)
	got := make(chan string, 10)
	service := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.URL.Path }))
	defer service.Close()
	defer func(real string) { apple = real }(apple)
	apple = service.URL
	server := "http://" + w.address
	stop := w.start("--url", server)
	w.fails(w.home, "no device yet", "", "dfl push test")

	link := strings.TrimSpace(w.must(w.home, "", "dfl inbox --name iphone"))
	jar, _ := cookiejar.New(nil)
	p := &phone{T: t, browser: http.Client{Jar: jar}, server: server}
	if page := p.page("POST", strings.TrimPrefix(link, server)); !strings.Contains(page, "Turn on notifications") {
		t.Fatalf("after connecting: %s", page)
	}
	page := p.page("POST", "/inbox/messages")
	_, address, _ := strings.Cut(page, "bark://addServer?address=")
	address, _, _ = strings.Cut(address, `"`)
	address, _ = url.QueryUnescape(address)
	if !strings.HasPrefix(address, server+"/push/app/") {
		t.Fatalf("the link has the address %q: %s", address, page)
	}
	w.fails(w.home, "has not connected yet", "", "dfl push test")
	token := strings.Repeat("a1", 32)
	if page := p.page("GET", strings.TrimPrefix(address, server)+"/register?key=&device_type=ios&devicetoken="+token); !strings.Contains(page, `"code":200`) {
		t.Fatalf("the app registers: %s", page)
	}
	if page := p.page("POST", "/inbox/messages/test"); !strings.Contains(page, "It works") {
		t.Errorf("a test from the page: %s", page)
	}
	w.fails(w.home, "no such device", "", "dfl push test --name mac")
	w.must(w.home, "", "dfl push test --name iphone")
	if len(got) != 2 || <-got != "/3/device/"+token || <-got != "/3/device/"+token {
		t.Error("Apple did not get two messages for the device")
	}
	stop()

	// While the server is off, a unit begins to wait. It tells so by itself.
	db, err := store.Open(t.Context(), home(w.home).database())
	if err != nil {
		t.Fatal(err)
	}
	key := unit.Key{Vessel: "maintenance", Project: "tiro", Instance: "dependencies", Subject: "lodash"}
	err = db.Change(t.Context(), key, func(*unit.Unit) (*unit.Unit, string, error) {
		u := unit.New(unit.Submission{Key: key, Message: "x", Priority: unit.Low, TriggerName: "scan"}, time.Now())
		return &u, "which one?", errors.Join(u.Start("mac", unit.Terms{VesselVersion: 1, Allowance: 60}, time.Now()), u.Ask(time.Now()))
	})
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	defer w.start()()
	select {
	case device := <-got:
		if device != "/3/device/"+token {
			t.Errorf("the question went to %q", device)
		}
	case <-time.After(10 * time.Second):
		t.Error("nothing tells that a unit waits")
	}
	if out := w.must(w.home, "", "dfl push list"); out != "iphone\n" {
		t.Errorf("list: %q", out)
	}
	w.must(w.home, "", "dfl push remove --name iphone")
	w.fails(w.home, "no such device", "", "dfl push remove --name iphone")
}

func TestConnectCanBeStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	silent, _ := io.Pipe()
	if err := run(ctx, whole, []string{"connect", "--with-token", "--server", "http://127.0.0.1:1"}, silent, io.Discard, io.Discard); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

// asks runs connect on a new computer. It returns the link and the code that
// it shows, and how it ends.
func (w *world) asks(home string, flags ...string) (link, code string, ended func() (string, error)) {
	w.t.Helper()
	w.t.Setenv("DELTA_FLUME_HOME", home)
	lines, says := io.Pipe()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		err := run(w.t.Context(), whole, append([]string{"connect", "--server", "http://" + w.address}, flags...), nil, &out, says)
		says.CloseWithError(err)
		done <- err
	}()
	text := bufio.NewScanner(lines)
	for code == "" && text.Scan() {
		if line := strings.TrimSpace(text.Text()); strings.HasPrefix(line, "http") {
			link = line
		} else if _, after, ok := strings.Cut(line, "same code there: "); ok {
			code = after
		}
	}
	if link == "" || code == "" {
		w.t.Fatalf("it shows no link and code: %v", text.Err())
	}
	go io.Copy(io.Discard, lines)
	return link, code, func() (string, error) { err := <-done; return out.String(), err }
}

// TestANewComputer goes the way that a person does, from connect to check.
func TestANewComputer(t *testing.T) {
	defer func(real time.Duration) { askEvery = real }(askEvery)
	askEvery = 10 * time.Millisecond
	w := newWorld(t)
	server := "http://" + w.address
	defer w.start("--url", server)()
	jar, _ := cookiejar.New(nil)
	p := &phone{T: t, browser: http.Client{Jar: jar}, server: server}
	p.page("POST", strings.TrimPrefix(strings.TrimSpace(w.must(w.home, "", "dfl inbox --name iphone")), server))

	laptop := filepath.Join(t.TempDir(), "laptop")
	w.fails(laptop, "not connected", "", "dfl check")
	link, code, ended := w.asks(laptop, "--name", "macbook")
	path := strings.TrimPrefix(link, server)
	if page := p.page("GET", path); !strings.Contains(page, "Let macbook in?") || !strings.Contains(page, code) {
		t.Fatalf("the page does not show the name and the code %s: %s", code, page)
	}
	if page := p.page("POST", path+"/refuse"); !strings.Contains(page, "macbook was refused") {
		t.Errorf("refusing: %s", page)
	}
	if out, err := ended(); err == nil || !strings.Contains(err.Error(), "you refused") {
		t.Errorf("a refused computer: %q, %v", out, err)
	}
	if _, err := os.Stat(home(laptop).connectionFile()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused computer has saved something: %v", err)
	}

	link, _, ended = w.asks(laptop, "--name", "macbook")
	if page := p.page("POST", strings.TrimPrefix(link, server)+"/allow"); !strings.Contains(page, "macbook is connected") {
		t.Errorf("allowing: %s", page)
	}
	if out, err := ended(); err != nil || out != "connected to "+server+" as macbook (device)\n" {
		t.Fatalf("an allowed computer: %q, %v", out, err)
	}
	if info, err := os.Stat(home(laptop).connectionFile()); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("only the owner may read the token: %v, %v", info, err)
	}
	if out := w.must(laptop, "", "dfl check"); !strings.Contains(out, "ok  server  "+server+" answers in ") || !strings.HasSuffix(out, "ok  access  macbook, may do everything\n") {
		t.Errorf("check: %q", out)
	}
	if out := w.must(laptop, "", "dfl connect --server "+server+"/"); !strings.HasPrefix(out, "already connected to "+server+" as macbook") {
		t.Errorf("connecting again: %q", out)
	}

	// A computer that also runs a node has two connections.
	node := w.must(w.home, "", "dfl token create --name builder --kind node")
	w.must(laptop, node, "dfl connect --with-token --server "+server)
	if out := w.must(laptop, "", "dfl check"); !strings.Contains(out, "macbook, may do everything") || !strings.HasSuffix(out, "ok  node    builder, may only run agents\n") {
		t.Errorf("check with a node: %q", out)
	}

	// It is shut out, and can ask again.
	w.must(w.home, "", "dfl token remove --name macbook")
	if out, err := w.on(laptop, "", "dfl check"); err == nil || !strings.Contains(err.Error(), "does not know this token") || !strings.Contains(out, "ok  server") {
		t.Errorf("check without access: %q, %v", out, err)
	}
	link, _, ended = w.asks(laptop, "--name", "macbook")
	p.page("POST", strings.TrimPrefix(link, server)+"/allow")
	if out, err := ended(); err != nil || !strings.Contains(out, "as macbook (device)") {
		t.Errorf("connecting once more: %q, %v", out, err)
	}
}

func TestWrongUsage(t *testing.T) {
	t.Setenv("DELTA_FLUME_HOME", t.TempDir())
	for _, tc := range []struct{ line, says string }{
		{"delta-flume", "delta-flume serve"},
		{"delta-flume land", `no command "land"`},
		{"dfl project", `no command "project"`},
		{"flume trigger", `that command is "delta trigger"`},
		{"delta token list", `that command is "delta-flume token list"`},
		{"delta trigger", "--key, --message, --priority, --trigger-name missing"},
		{"delta trigger lodash", `"lodash" has no flag in front of it`},
		{"delta trigger --key lodash", "want <vessel>/<project>/<instance>/<subject>"},
		{"delta trigger --priority urgent", "want low, normal, high or critical"},
		{"dfl token create --name x", "--kind missing"},
		{"dfl token create --name x --kind admin", "want device, script or node"},
	} {
		words := strings.Fields(tc.line)
		var stderr bytes.Buffer
		if err := run(t.Context(), words[0], words[1:], nil, io.Discard, &stderr); !errors.Is(err, errUsage) || !strings.Contains(stderr.String(), tc.says) {
			t.Errorf("%s: got %v and %q, want %q", tc.line, err, stderr.String(), tc.says)
		}
	}
	var out bytes.Buffer
	if err := run(t.Context(), "delta", []string{"help"}, nil, &out, io.Discard); err != nil || !strings.Contains(out.String(), "delta trigger") || strings.Contains(out.String(), "serve") {
		t.Errorf("delta help: %v, %q", err, out.String())
	}
}

func TestCodeForAPhone(t *testing.T) {
	const link = "https://mini.example.ts.net:7420/inbox/connect/ABC"
	if got := forPhone(link, true); strings.Count(got, "\n") < 15 || !strings.Contains(got, "▀") {
		t.Errorf("in a terminal: %q", got)
	}
	if got := forPhone(link, false); got != "" {
		t.Errorf("elsewhere: %q", got)
	}
	if got := forPhone("http://127.0.0.1:7420/inbox/connect/ABC", true); !strings.Contains(got, "--url") || strings.Contains(got, "▀") {
		t.Errorf("a link that no phone can open: %q", got)
	}
}

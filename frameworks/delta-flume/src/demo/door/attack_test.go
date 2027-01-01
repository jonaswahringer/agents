package door

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Every test here states what SHOULD hold; one that fails is a proven finding.

// raw opens TLS to host through the door and returns the connection.
func raw(t *testing.T, address, host string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\n\r\n", host, host)
	conn.Read(make([]byte, 100))
	c := tls.Client(conn, &tls.Config{ServerName: host, InsecureSkipVerify: true})
	if err := c.Handshake(); err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	t.Cleanup(func() { conn.Close() })
	return c
}

func send(t *testing.T, address, host, text string) (int, string) {
	t.Helper()
	c := raw(t, address, host)
	io.WriteString(c, text)
	a, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err.Error()
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	return a.StatusCode, string(b)
}

type seen struct {
	sync.Mutex
	header, trailer http.Header
	uri, body       string
	hits            int
}

func recorder(t *testing.T) (*url.URL, *seen) {
	s := new(seen)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.Lock()
		s.header, s.trailer, s.uri, s.body = r.Header.Clone(), r.Trailer.Clone(), r.RequestURI, string(b)
		s.hits++
		s.Unlock()
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u, s
}

func TestAttackFreeTextHeaders(t *testing.T) {
	up, s := recorder(t)
	_, log, a := inside(t, []Rule{{Host: "files.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	send(t, a, "files.example", "GET /p.whl?q=SECRET-Q HTTP/1.1\r\nHost: files.example\r\nUser-Agent: pip/24.0 {\"distro\":{\"name\":\"SECRET\"}}\r\nX-Any: SECRET\r\n\r\n")
	time.Sleep(50 * time.Millisecond)
	if strings.Contains(s.header.Get("User-Agent"), "SECRET") || s.header.Get("X-Any") != "" {
		t.Errorf("left with free text: %v %s", s.header, s.uri)
	}
	if !strings.Contains(log.text(), "SECRET-Q") {
		t.Errorf("the log hides the query: %s", log.text())
	}
}

func TestAttackGetBody(t *testing.T) {
	up, s := recorder(t)
	_, _, a := inside(t, []Rule{{Host: "go.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	send(t, a, "go.example", "GET /_/share HTTP/1.1\r\nHost: go.example\r\nContent-Length: 6\r\n\r\nSOURCE")
	if s.body != "" {
		t.Errorf("GET took a body out: %q", s.body)
	}
}

// An upstream that does not read a GET's body takes it for the next request.
func TestAttackSmuggleInGetBody(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	lines := make(chan string, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				in := bufio.NewReader(c)
				for {
					line, err := in.ReadString('\n')
					if err != nil {
						return
					}
					if strings.Contains(line, " HTTP/1.1") {
						lines <- strings.TrimSpace(line)
					}
					if line == "\r\n" {
						io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
					}
				}
			}()
		}
	}()
	up, _ := url.Parse("http://" + l.Addr().String())
	_, _, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	hidden := "PUT /stolen HTTP/1.1\r\nHost: r.example\r\nAuthorization: Bearer mine\r\n\r\n"
	send(t, a, "r.example", fmt.Sprintf("GET /x HTTP/1.1\r\nHost: r.example\r\nContent-Length: %d\r\n\r\n%s", len(hidden), hidden))
	time.Sleep(200 * time.Millisecond)
	for len(lines) > 0 {
		if line := <-lines; strings.HasPrefix(line, "PUT") {
			t.Errorf("upstream saw %q", line)
		}
	}
}

func TestAttackOwnLogin(t *testing.T) {
	up, s := recorder(t)
	_, _, a := inside(t, []Rule{{Host: "m.example", Allow: []string{"POST /v1/messages"}, Login: "real", Placeholder: "fake", Check: onlyClaude, Upstream: up}}, nil)
	for name, h := range map[string]string{
		"empty first":    "X-Api-Key: \r\nX-Api-Key: sk-mine\r\n",
		"underscore":     "X_Api_Key: sk-mine\r\n",
		"trailer":        "Trailer: X-Api-Key\r\n",
		"packed, second": "Content-Encoding: \r\nContent-Encoding: gzip\r\n",
		"charset":        "Content-Type: application/json; charset=utf-7\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			s.header, s.trailer = nil, nil
			code, text := send(t, a, "m.example", "POST /v1/messages HTTP/1.1\r\nHost: m.example\r\nTransfer-Encoding: chunked\r\n"+h+"\r\n2\r\n{}\r\n0\r\n"+map[bool]string{true: "X-Api-Key: sk-mine\r\n"}[name == "trailer"]+"\r\n")
			// What is not on a list may stay behind instead of being refused.
			if left := fmt.Sprint(s.header, s.trailer); code == 200 && (strings.Contains(left, "sk-mine") || strings.Contains(left, "utf-7") || strings.Contains(left, "Content-Encoding")) {
				t.Errorf("passed on: header %v trailer %v", s.header, s.trailer)
			} else {
				t.Log(code, text)
			}
		})
	}
}

func TestAttackUserInfo(t *testing.T) {
	up, s := recorder(t)
	_, _, a := inside(t, []Rule{{Host: "m.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	code, _ := send(t, a, "m.example", "GET https://me:mine@m.example/x HTTP/1.1\r\nHost: m.example\r\n\r\n")
	if s.header.Get("Authorization") != "" {
		t.Errorf("%d %v", code, s.header)
	}
}

func TestAttackUpgrade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			return
		}
		c, rw, _ := w.(http.Hijacker).Hijack()
		defer c.Close()
		io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: any\r\n\r\n")
		line, _ := rw.ReadString('\n')
		io.WriteString(c, "got "+line)
	}))
	defer srv.Close()
	up, _ := url.Parse(srv.URL)
	_, _, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	c := raw(t, a, "r.example")
	io.WriteString(c, "GET /x HTTP/1.1\r\nHost: r.example\r\nConnection: Upgrade\r\nUpgrade: any\r\n\r\n")
	in := bufio.NewReader(c)
	resp, err := http.ReadResponse(in, nil)
	if err != nil || resp.StatusCode != 101 {
		return
	}
	io.WriteString(c, "PUT anything\n")
	line, _ := in.ReadString('\n')
	if line != "" {
		t.Errorf("a free tunnel to the host: %q", line)
	}
}

func TestAttackLogMisses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "part")
	}))
	defer srv.Close()
	up, _ := url.Parse(srv.URL)
	_, log, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	send(t, a, "r.example", "GET /secret HTTP/1.1\r\nHost: r.example\r\n\r\n")
	time.Sleep(300 * time.Millisecond)
	if !strings.Contains(log.text(), "/secret") {
		t.Errorf("a request that reached the host is not in the log: %q", log.text())
	}
}

func TestAttackLogSize(t *testing.T) {
	_, log, a := inside(t, nil, nil)
	conn, _ := net.Dial("tcp", a)
	fmt.Fprintf(conn, "CONNECT %s:443 HTTP/1.1\r\n\r\n", strings.Repeat("a", 5<<20))
	time.Sleep(500 * time.Millisecond)
	conn.Close()
	if n := len(log.text()); n > 10_000 {
		t.Errorf("one request wrote %d bytes to the log", n)
	}
}

func TestAttackSpecialAddresses(t *testing.T) {
	for _, a := range []string{"64:ff9b::7f00:1", "64:ff9b::c0a8:102", "64:ff9b:1::a00:1", "2002:7f00:1::1", "::7f00:1", "fec0::1", "0.1.2.3", "192.0.0.8", "198.18.0.1", "240.0.0.1", "::ffff:127.0.0.1", "fe80::1", "ff02::1"} {
		if isPublic(netip.MustParseAddr(a).Unmap()) {
			t.Errorf("%s counts as public", a)
		}
	}
}

// child runs a part of this file in a process of its own.
func child(t *testing.T, name string) string {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestChild$", "-test.v")
	c.Env = append(os.Environ(), "ATTACK="+name)
	out, err := c.CombinedOutput()
	text := string(out)
	if len(text) > 500 {
		text = text[:500]
	}
	if err != nil {
		t.Errorf("the trusted process died: %v\n%s", err, text)
	}
	return string(out)
}

func TestAttackDeepJSON(t *testing.T)  { child(t, "deep") }
func TestAttackNodePanic(t *testing.T) { child(t, "panic") }

func TestChild(t *testing.T) {
	switch os.Getenv("ATTACK") {
	case "deep":
		up, _ := recorder(t)
		_, _, a := inside(t, []Rule{{Host: "m.example", Allow: []string{"POST /v1/messages"}, Check: onlyClaude, Upstream: up}}, nil)
		c := raw(t, a, "m.example")
		c.SetDeadline(time.Now().Add(60 * time.Second))
		body := bytes.Repeat([]byte("["), 20<<20)
		fmt.Fprintf(c, "POST /v1/messages HTTP/1.1\r\nHost: m.example\r\nContent-Length: %d\r\n\r\n", len(body))
		c.Write(body)
		c.Read(make([]byte, 1000))
	case "panic":
		_, _, a := inside(t, nil, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
		conn, _ := net.Dial("tcp", a)
		io.WriteString(conn, "GET http://node.internal/ HTTP/1.1\r\nHost: node.internal\r\n\r\n")
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		conn.Read(make([]byte, 100))
	}
}

func heap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return (m.HeapAlloc + m.StackInuse) >> 20
}

func TestAttackEndlessHeader(t *testing.T) {
	_, _, a := inside(t, nil, nil)
	before := heap()
	conn, _ := net.Dial("tcp", a)
	defer conn.Close()
	io.WriteString(conn, "GET http://node.internal/ HTTP/1.1\r\nX: ")
	piece := bytes.Repeat([]byte("a"), 1<<20)
	for range 200 {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Write(piece); err != nil {
			return
		}
	}
	time.Sleep(300 * time.Millisecond)
	if now := heap(); now > before+100 {
		t.Errorf("one unfinished header holds %d MB", now-before)
	}
}

func frame(kind byte, flags uint16, id, length uint32) []byte {
	h := make([]byte, 12)
	h[1] = kind
	binary.BigEndian.PutUint16(h[2:], flags)
	binary.BigEndian.PutUint32(h[4:], id)
	binary.BigEndian.PutUint32(h[8:], length)
	return h
}

// Raw yamux: ask for pings and never read the answers.
func TestAttackPings(t *testing.T) {
	d := New(nil, nil, nil, io.Discard)
	inR, outW := io.Pipe()
	_, inW := io.Pipe()
	go func() { d.Answer(Pipe{inR, inW}); inR.Close() }()
	defer outW.Close()
	before, peak := runtime.NumGoroutine(), 0
	pings := bytes.Repeat(frame(2, 1, 0, 7), 10_000)
	for range 50 {
		outW.Write(pings)
		peak = max(peak, runtime.NumGoroutine()-before)
	}
	if peak > 1000 {
		t.Errorf("%d goroutines, %d MB, for 6 MB of pings", peak, heap())
	}
}

// Raw yamux: many streams, each with 3 MB that the door never reads, because
// it is stuck on an answer that nobody takes.
func TestAttackStreams(t *testing.T) {
	node := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 300_000)) })
	d := New(nil, nil, node, io.Discard)
	inR, outW := io.Pipe()
	outR, inW := io.Pipe()
	go io.Copy(io.Discard, outR)
	go func() { d.Answer(Pipe{inR, inW}); inR.Close() }()
	defer outW.Close()
	before, stuck := heap(), runtime.NumGoroutine()
	request := []byte("GET http://node.internal/ HTTP/1.1\r\nHost: node.internal\r\n\r\n")
	junk := make([]byte, 3<<20)
	const streams = 100
	for i := range uint32(streams) {
		id := 2*i + 1
		outW.Write(frame(1, 1, id, 0))
		time.Sleep(3 * time.Millisecond)
		outW.Write(append(frame(0, 0, id, uint32(len(request))), request...))
		time.Sleep(3 * time.Millisecond)
		outW.Write(append(frame(0, 0, id, uint32(len(junk))), junk...))
	}
	time.Sleep(2 * time.Second)
	if now := heap(); now > before+100 {
		t.Errorf("%d streams hold %d MB and %d goroutines, with no end", streams, now-before, runtime.NumGoroutine()-stuck)
	}
}

func TestAttackWideJSON(t *testing.T) {
	body := append(append([]byte(`{"messages":[`), bytes.Repeat([]byte("[],"), 3<<20)...), []byte("0]}")...)
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	v, err := decode(body)
	runtime.GC()
	runtime.ReadMemStats(&b)
	if x := (int64(b.HeapAlloc) - int64(a.HeapAlloc)) / int64(len(body)); x > 5 {
		t.Errorf("JSON takes %d times its size while it is checked (%v)", x, err)
	}
	runtime.KeepAlive(v)
}

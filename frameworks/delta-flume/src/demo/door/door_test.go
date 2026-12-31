package door

import (
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type buffer struct {
	sync.Mutex
	bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) { b.Lock(); defer b.Unlock(); return b.Buffer.Write(p) }
func (b *buffer) text() string                { b.Lock(); defer b.Unlock(); return b.Buffer.String() }

// inside is a sandbox: a client whose only way out is the pipe.
func inside(t *testing.T, rules []Rule, node http.Handler) (*http.Client, *buffer, string) {
	t.Helper()
	ca, err := NewAuthority()
	if err != nil {
		t.Fatal(err)
	}
	log := new(buffer)
	d := New(ca, rules, node, log)
	inR, outW := io.Pipe()
	outR, inW := io.Pipe()
	go d.Answer(Pipe{inR, inW})
	ready := make(chan struct{})
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	address := free.Addr().String()
	free.Close()
	go Link(address, Pipe{outR, outW}, func() { close(ready) })
	<-ready
	t.Cleanup(func() { inW.Close(); outW.Close() })
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca.PEM)
	proxy, _ := url.Parse("http://" + address)
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), TLSClientConfig: &tls.Config{RootCAs: pool}}}, log, address
}

func upstream(t *testing.T) (*url.URL, *http.Request) {
	got := new(http.Request)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(r.Context())
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, "from upstream")
	}))
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	return u, got
}

func do(t *testing.T, c *http.Client, method, address string, header ...string) (int, string) {
	t.Helper()
	content := "body"
	if method == http.MethodGet {
		content = ""
	}
	r, err := http.NewRequest(method, address, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
		if header[i] == "Host" {
			r.Host = header[i+1]
		}
	}
	answer, err := c.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer answer.Body.Close()
	text, _ := io.ReadAll(answer.Body)
	return answer.StatusCode, string(text)
}

func TestDoor(t *testing.T) {
	up, got := upstream(t)
	c, log, _ := inside(t, []Rule{
		{Host: "registry.example", Allow: []string{"GET /**"}, Upstream: up},
		{Host: "model.example", Allow: []string{"POST /v1/messages"}, Login: "real", Placeholder: "fake", Upstream: up},
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "node "+r.URL.Path) }))
	for name, try := range map[string]struct {
		method, address string
		header          []string
		code            int
		want            string
	}{
		"package":              {"GET", "https://registry.example/left-pad", nil, 200, "from upstream"},
		"upload":               {"PUT", "https://registry.example/left-pad", nil, 403, "not allowed"},
		"own login":            {"GET", "https://registry.example/x", []string{"Authorization", "Bearer mine"}, 403, "not from the node"},
		"other host inside":    {"GET", "https://registry.example/x", []string{"Host", "evil.example"}, 403, "came as"},
		"model":                {"POST", "https://model.example/v1/messages", []string{"X-Api-Key", "fake"}, 200, "from upstream"},
		"model, other path":    {"POST", "https://model.example/v1/files", []string{"X-Api-Key", "fake"}, 403, "not allowed"},
		"model, own account":   {"POST", "https://model.example/v1/messages", []string{"X-Api-Key", "sk-mine"}, 403, "not from the node"},
		"model, way around":    {"POST", "https://model.example/v1/messages/../files", []string{"X-Api-Key", "fake"}, 403, "not allowed"},
		"model, encoded":       {"POST", "https://model.example/v1/messages%2f..%2ffiles", []string{"X-Api-Key", "fake"}, 403, "not allowed"},
		"unknown host":         {"GET", "https://evil.example/", nil, 0, "Forbidden"},
		"other port":           {"GET", "https://registry.example:8443/", nil, 0, "Forbidden"},
		"without encryption":   {"GET", "http://registry.example/", nil, 403, "only https"},
		"node":                 {"POST", "http://node.internal/pr", nil, 200, "node /pr"},
		"service on this host": {"GET", "http://127.0.0.1:8799/", nil, 403, "only https"},
	} {
		t.Run(name, func(t *testing.T) {
			code, text := do(t, c, try.method, try.address, try.header...)
			if code != try.code || !strings.Contains(text, try.want) {
				t.Fatalf("got %d %q, want %d %q\n%s", code, text, try.code, try.want, log.text())
			}
		})
	}
	do(t, c, "POST", "https://model.example/v1/messages", "Authorization", "Bearer fake")
	if got.Header.Get("Authorization") != "Bearer real" {
		t.Fatalf("the host got %q", got.Header.Get("Authorization"))
	}
	if strings.Contains(log.text(), "real") && strings.Contains(log.text(), "Bearer") {
		t.Fatal("the log has the login")
	}
}

func TestPackedContent(t *testing.T) {
	up, seen := recorder(t)
	c, _, _ := inside(t, []Rule{{Host: "m.example", Allow: []string{"POST /x"}, Upstream: up, Check: func(b []byte) string {
		if bytes.Contains(b, []byte("bad")) {
			return "bad"
		}
		return ""
	}}}, nil)
	pack := func(text []byte) string {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write(text)
		w.Close()
		return b.String()
	}
	for name, try := range map[string]struct {
		content, how string
		code         int
	}{
		"packed":       {pack([]byte("good")), "gzip", 200},
		"hidden in it": {pack([]byte("bad")), "gzip", 403},
		"packed twice": {pack([]byte(pack([]byte("bad")))), "gzip, gzip", 403},
		"unknown":      {"good", "br", 403},
		"not packed":   {"good", "gzip", 403},
		"grows a lot":  {pack(make([]byte, maxBody+1)), "gzip", 403},
	} {
		r, _ := http.NewRequest("POST", "https://m.example/x", strings.NewReader(try.content))
		r.Header.Set("Content-Encoding", try.how)
		a, err := c.Do(r)
		if err != nil || a.StatusCode != try.code {
			t.Errorf("%s: %v %v", name, a, err)
		}
		if err == nil {
			a.Body.Close()
		}
		if name == "packed" && (seen.body != "good" || seen.header.Get("Content-Encoding") != "") {
			t.Errorf("the host got %q %v", seen.body, seen.header)
		}
	}
}

func TestHidingBehindAnAllowedHost(t *testing.T) {
	up, _ := upstream(t)
	_, log, address := inside(t, []Rule{{Host: "registry.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(conn, "CONNECT registry.example:443 HTTP/1.1\r\nHost: registry.example:443\r\n\r\n")
	conn.Read(make([]byte, 100))
	if tls.Client(conn, &tls.Config{ServerName: "evil.example", InsecureSkipVerify: true}).Handshake() == nil {
		t.Fatal("it could name another host inside")
	}
	if !strings.Contains(log.text(), "refused: it hid behind registry.example") {
		t.Fatal(log.text())
	}
}

func TestPublic(t *testing.T) {
	for address, want := range map[string]bool{
		"1.1.1.1": true, "2606:4700::1111": true, "127.0.0.1": false, "192.168.1.2": false, "10.0.0.1": false,
		"169.254.169.254": false, "100.101.102.103": false, "::1": false, "fd7a:115c:a1e0::1": false, "0.0.0.0": false,
	} {
		if isPublic(netip.MustParseAddr(address)) != want {
			t.Errorf("%s: want %v", address, want)
		}
	}
}

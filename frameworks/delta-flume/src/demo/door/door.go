// Package door is the only way out of a sandbox. A sandbox has no network of
// its own. Every connection that starts in it arrives here through one pipe,
// and the door reads each request before it passes it on.
//
// What is in the sandbox counts as hostile. So a request is made anew from the
// few parts that a rule allows, instead of taking bad parts out of it.
package door

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Rule lets requests to one host through.
type Rule struct {
	// Host is a name, or Any for every host without a rule of its own.
	Host string
	// Allow are the requests, such as "GET /**" or "POST /v1/messages". The
	// last part of a path can be ** for everything below it.
	Allow []string
	// Path looks closer at the path of a request on the list, and says why it
	// may not leave.
	Path func(path string) (why string)
	// Headers go through besides the usual ones. One can end in *.
	Headers []string
	// Login is added to a request that carries Placeholder. A request that
	// carries any other login is refused, so nobody can use their own account
	// at this host to take something out.
	Login, Placeholder string
	// Check reads the content of a request and says why it may not leave.
	Check func(body []byte) (why string)
	// Upstream is where the requests really go. For tests.
	Upstream *url.URL
	// Socket is where a service on this machine listens, which speaks plain
	// http. It gets every request to Host, and decides itself.
	Socket string
}

// Entry is one request, as the log keeps it.
type Entry struct {
	Time   time.Time `json:"time"`
	Host   string    `json:"host"`
	Method string    `json:"method,omitempty"`
	Path   string    `json:"path,omitempty"` // with the query
	Out    int64     `json:"out,omitempty"`  // bytes of content that left with it
	Told   []string  `json:"told,omitempty"` // the usual headers that left with it
	Result string    `json:"result"`
}

// Door serves one sandbox.
type Door struct {
	rules map[string]Rule
	// node answers requests to the host named node.
	node http.Handler
	ca   *Authority
	out  *http.Transport
	// holding lets the content of few requests be here at a time.
	holding chan struct{}

	mu     sync.Mutex
	log    io.Writer
	logged int
}

// Any is every site on the internet. A sandbox that may read all of them can
// also tell them something, in the address that it asks for. So it is only for
// work that knows no secrets, such as research.
const Any = "*"

// Node is the name that a sandbox reaches its node by.
const Node = "node.internal"

// What a sandbox can take of this machine at most.
const (
	maxHeader  = 64 << 10
	maxAddress = 2000     // so the log has all of one that leaves
	maxBody    = 32 << 20 // the model's API takes no more
	maxLog     = 64 << 20
	maxNode    = 128 << 20 // a pack of commits, see repo.MaxPack, or a project to build
)

// New makes a door. It writes what goes through it, and what it stops, to log.
func New(ca *Authority, rules []Rule, node http.Handler, log io.Writer) *Door {
	d := &Door{rules: map[string]Rule{}, node: node, ca: ca, log: log, holding: make(chan struct{}, 4)}
	for _, rule := range rules {
		d.rules[rule.Host] = rule
	}
	d.out = &http.Transport{DialContext: public, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 1 << 20}
	return d
}

// note writes to the log, and says whether that worked. Nothing may leave
// without a trace, so a log that is full or broken closes the door.
func (d *Door) note(e Entry) bool {
	e.Time = time.Now()
	for _, text := range []*string{&e.Host, &e.Method, &e.Path, &e.Result} {
		if len(*text) > maxAddress {
			*text = strings.ToValidUTF8((*text)[:maxAddress], "") + fmt.Sprintf("… (%d bytes)", len(*text))
		}
	}
	line, err := json.Marshal(e)
	if err != nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.logged+len(line) > maxLog {
		return false
	}
	n, err := d.log.Write(append(line, '\n'))
	d.logged += n
	return err == nil
}

// Serve answers one connection from the sandbox, as a web proxy does.
func (d *Door) Serve(conn net.Conn) { serve(conn, http.HandlerFunc(d.outer)) }

// outer takes a request to open an encrypted connection, or one without
// encryption, which only this machine takes.
func (d *Door) outer(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		d.connect(w, r)
		return
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	to := d.here(host)
	if to == nil {
		d.refuse(w, Entry{Host: host, Method: r.Method, Path: r.URL.RequestURI()}, "only https is allowed, and only to the hosts on the list")
		return
	}
	if !d.note(Entry{Host: host, Method: r.Method, Path: r.URL.RequestURI(), Out: r.ContentLength, Result: "to this machine"}) {
		http.Error(w, "the door cannot write its log", http.StatusServiceUnavailable)
		return
	}
	r.URL.Scheme, r.URL.Host = "", ""
	r.Body = http.MaxBytesReader(w, r.Body, maxNode)
	to.ServeHTTP(w, r)
}

// here is what answers for a name on this machine: the node, or a service that
// listens on a socket.
func (d *Door) here(host string) http.Handler {
	if host == Node {
		return d.node
	}
	socket := d.rules[host].Socket
	if socket == "" {
		return nil
	}
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) { p.Out.URL.Scheme, p.Out.URL.Host = "http", host },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		}},
		FlushInterval: -1, // what a build says comes in pieces
		ErrorLog:      log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			d.note(Entry{Host: host, Method: r.Method, Path: r.URL.RequestURI(), Result: "no answer: " + err.Error()})
			http.Error(w, host+" does not answer", http.StatusBadGateway)
		},
	}
}

func (d *Door) refuse(w http.ResponseWriter, e Entry, why string) {
	e.Result = "refused: " + why
	d.note(e)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintf(w, "The sandbox does not let this out: %s.\n", why)
}

func (d *Door) rule(host string) (Rule, bool) {
	host = strings.ToLower(host)
	if rule, ok := d.rules[host]; ok && host != Any {
		return rule, true
	}
	rule, ok := d.rules[Any]
	rule.Host = host
	return rule, ok && siteName.MatchString(host)
}

// siteName is a name on the internet, so no address and no local name.
var siteName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// connect opens the encrypted connection that the sandbox asks for and reads
// what is in it.
func (d *Door) connect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	rule, known := d.rule(host)
	if err != nil || port != "443" || !known || rule.Socket != "" {
		d.refuse(w, Entry{Host: r.Host, Method: r.Method}, "it is not on the list")
		return
	}
	conn, in, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
	inner := tls.Server(&buffered{conn, in.Reader}, &tls.Config{
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			// Many hosts share an address, so the name inside has to be the
			// one that was let through.
			if hello.ServerName != "" && !strings.EqualFold(hello.ServerName, rule.Host) {
				d.note(Entry{Host: hello.ServerName, Method: r.Method, Result: "refused: it hid behind " + rule.Host})
				return nil, errors.New("another name than the one that was allowed")
			}
			return d.ca.For(rule.Host)
		},
	})
	defer inner.Close()
	inner.SetDeadline(time.Now().Add(20 * time.Second))
	if err := inner.Handshake(); err != nil {
		d.note(Entry{Host: rule.Host, Method: r.Method, Result: "no connection: " + err.Error()})
		return
	}
	inner.SetDeadline(time.Time{})
	serve(inner, d.through(rule))
}

// through passes on what the rule allows.
func (d *Door) through(rule Rule) http.Handler {
	proxy := &httputil.ReverseProxy{
		Transport:     d.out,
		FlushInterval: -1, // a model's answer comes in pieces
		ErrorLog:      log.New(io.Discard, "", 0),
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "https", rule.Host, rule.Host
			if rule.Upstream != nil {
				p.Out.URL.Scheme, p.Out.URL.Host = rule.Upstream.Scheme, rule.Upstream.Host
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			// Why is for the log, because it has addresses of this network.
			d.note(Entry{Host: rule.Host, Method: r.Method, Path: r.URL.RequestURI(), Result: "no answer: " + err.Error()})
			http.Error(w, "the host does not answer", http.StatusBadGateway)
		},
	}
	if rule.Upstream != nil {
		proxy.Transport = http.DefaultTransport
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := Entry{Host: rule.Host, Method: r.Method, Path: r.URL.RequestURI()}
		out, why := d.inspect(w, r, rule)
		if why != "" {
			d.refuse(w, e, why)
			return
		}
		// It is noted first, because an answer can be cut off.
		e.Out, e.Result = out.ContentLength, "passed on"
		for name := range usual {
			if value := out.Header.Get(name); value != "" && value != "*/*" {
				e.Told = append(e.Told, name+": "+value)
			}
		}
		if !d.note(e) {
			http.Error(w, "the door cannot write its log, so nothing leaves", http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, out)
	})
}

package door

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// inspect makes the request that may leave, or says why none may.
func (d *Door) inspect(w http.ResponseWriter, r *http.Request, rule Rule) (out *http.Request, why string) {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if !strings.EqualFold(host, rule.Host) {
		return nil, "the request is for " + short(host) + " but came as " + rule.Host
	}
	if !rule.Allows(r.Method, r.URL.EscapedPath()) {
		return nil, short(r.Method+" "+r.URL.Path) + " is not allowed at " + rule.Host
	}
	if rule.Path != nil {
		if why := rule.Path(r.URL.Path); why != "" {
			return nil, why
		}
	}
	if r.Header.Get("Upgrade") != "" {
		return nil, "it would become a connection that nobody can check"
	}
	if to := r.URL.RequestURI(); len(to) > maxAddress || !address.MatchString(to) {
		return nil, "its address is too long, or has more than plain characters"
	}
	header, why := rule.header(r.Header)
	if why != "" {
		return nil, why
	}
	// The content is taken in whole, so its length is certain, and nothing can
	// follow it that a host might take for another request.
	if r.ContentLength == 0 {
		return rule.request(r, header, nil), ""
	}
	d.holding <- struct{}{}
	free := sync.OnceFunc(func() { <-d.holding })
	defer func() {
		if out == nil {
			free()
		}
	}()
	patience := http.NewResponseController(w)
	patience.SetReadDeadline(time.Now().Add(time.Minute))
	content, err := unpacked(http.MaxBytesReader(w, r.Body, maxBody), r.Header.Values("Content-Encoding"))
	if err != nil {
		return nil, "its content cannot be read: " + err.Error()
	}
	patience.SetReadDeadline(time.Time{})
	if len(content) > 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return nil, "a request that only reads has no content"
	}
	if rule.Check != nil {
		if why := rule.Check(content); why != "" {
			return nil, why
		}
	}
	context.AfterFunc(r.Context(), free)
	return rule.request(r, header, &sent{content: content, free: free}), ""
}

// address is what one can look like, so that the log has all of it.
var address = regexp.MustCompile(`^[!-~]+$`)

// request is a new one with only what was checked.
func (rule Rule) request(r *http.Request, header http.Header, content *sent) *http.Request {
	out := &http.Request{
		Method: r.Method, Host: rule.Host, Header: header, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Body: http.NoBody,
		URL: &url.URL{Scheme: "https", Host: rule.Host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery},
	}
	if content != nil {
		out.Body, out.ContentLength = content, int64(len(content.content))
	}
	return out.WithContext(r.Context())
}

// sent is content on its way out. It is let go of at its end, because the
// answer can take minutes and many requests can wait for one.
type sent struct {
	content []byte
	free    func()
}

func (s *sent) Read(p []byte) (n int, err error) {
	n = copy(p, s.content)
	if s.content = s.content[n:]; len(s.content) == 0 {
		s.content, err = nil, io.EOF
		s.free()
	}
	return n, err
}

func (s *sent) Close() error { return nil }

// unpacked reads content that may be packed, as npm's is for an audit. It
// leaves unpacked, so the host reads the same as the door.
func unpacked(from io.Reader, how []string) ([]byte, error) {
	switch strings.Join(how, ", ") {
	case "", "identity":
	case "gzip":
		in, err := gzip.NewReader(from)
		if err != nil {
			return nil, err
		}
		from = in
	default:
		return nil, errors.New("it is packed in a way that the door does not know")
	}
	content, err := io.ReadAll(io.LimitReader(from, maxBody+1))
	if err == nil && len(content) > maxBody {
		err = errors.New("it is too large")
	}
	return content, err
}

func short(text string) string {
	if len(text) > 200 {
		return strings.ToValidUTF8(text[:200], "") + "…"
	}
	return text
}

// usual are the headers that every host gets, and what they can look like.
// Hosts publish some of what they are told, such as who downloads what, so
// there is no room for free text.
var usual = map[string]*regexp.Regexp{
	"Accept":            regexp.MustCompile(`^[\w*+./;=, -]{0,200}$`),
	"Accept-Encoding":   regexp.MustCompile(`^[a-z0-9*;=., -]{0,60}$`),
	"Content-Type":      regexp.MustCompile(`^application/json$`),
	"If-Modified-Since": regexp.MustCompile(`^[\w:, -]{0,40}$`),
	"If-None-Match":     regexp.MustCompile(`^(W/)?"[\w+/=:.-]{0,100}"$`),
	"If-Range":          regexp.MustCompile(`^(W/)?"[\w+/=:.-]{0,100}"$`),
	"Range":             regexp.MustCompile(`^bytes=[0-9]*-[0-9]*$`),
}

// logins are the headers that say who is asking, and the only form that each
// can have. No host needs the last two.
var logins = map[string]string{"Authorization": "Bearer %s", "X-Api-Key": "%s", "Proxy-Authorization": "", "Cookie": ""}

// header makes the headers that leave: the usual ones, those of the rule, and
// the real login in the place of the placeholder. Others stay behind.
func (rule Rule) header(from http.Header) (to http.Header, why string) {
	to = http.Header{"User-Agent": {"delta-flume"}}
	for name, form := range usual {
		if value := from.Get(name); value != "" && form.MatchString(value) {
			to.Set(name, value)
		}
	}
	for name, values := range from {
		if slices.ContainsFunc(rule.Headers, func(allowed string) bool {
			start, any := strings.CutSuffix(allowed, "*")
			return name == allowed || any && strings.HasPrefix(name, start)
		}) {
			to.Set(name, strings.Join(values, ", "))
		}
	}
	for name, form := range logins {
		values := from.Values(name)
		if len(values) == 0 {
			continue
		}
		if len(values) > 1 || form == "" || rule.Placeholder == "" || values[0] != fmt.Sprintf(form, rule.Placeholder) {
			return nil, "it carries a login that is not from the node"
		}
		to.Set(name, fmt.Sprintf(form, rule.Login))
	}
	return to, ""
}

// Allows says whether a request for this path is on the list.
func (r Rule) Allows(method, escaped string) bool {
	// Encoded slashes and dots could mean another path to the host.
	plain, err := url.PathUnescape(escaped)
	if err != nil || strings.Contains(plain, "..") || path.Clean("/"+plain) != strings.TrimSuffix(plain, "/") && plain != "/" {
		return false
	}
	return slices.ContainsFunc(r.Allow, func(rule string) bool {
		m, p, _ := strings.Cut(rule, " ")
		if m != method && !(m == http.MethodGet && method == http.MethodHead) {
			return false
		}
		if below, ok := strings.CutSuffix(p, "**"); ok {
			return strings.HasPrefix(plain, below)
		}
		return plain == p
	})
}

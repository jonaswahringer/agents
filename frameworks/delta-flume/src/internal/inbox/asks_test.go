package inbox

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var digits = regexp.MustCompile(`<p class="digits">(\d{3} \d{3})</p>`)

// ask makes a browser that asks to be let in, and returns the code it shows.
func (w *world) ask() (cookies []*http.Cookie, code string) {
	w.Helper()
	mine := w.cookies
	defer func() { w.cookies = mine }()
	w.cookies = nil
	status, _, header := w.call("POST", "/inbox/ask", nil)
	answer := http.Response{Header: header}
	if w.cookies = answer.Cookies(); status != http.StatusSeeOther || len(w.cookies) != 1 {
		w.Fatalf("asking: %d %v", status, header)
	}
	status, page, _ := w.call("GET", "/inbox/", nil)
	found := digits.FindStringSubmatch(page)
	if status != http.StatusUnauthorized || found == nil {
		w.Fatalf("the page with the code: %d\n%s", status, page)
	}
	if !strings.Contains(page, "<main class=\"alone\" data-waits>") || !strings.Contains(page, `<noscript><meta http-equiv="refresh"`) {
		w.Errorf("the page does not wait, with and without scripts:\n%s", page)
	}
	return w.cookies, found[1]
}

func (w *world) names() (names []string) {
	w.Helper()
	all, err := w.db.Tokens(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	for _, t := range all {
		names = append(names, t.Name)
	}
	return names
}

func TestABrowserLetsInAnother(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	safari := w.cookies
	const bar = "Another browser wants to connect"
	if _, page, _ := w.call("GET", "/inbox/", nil); strings.Contains(page, bar) {
		t.Error("nobody asked yet")
	}
	_, before, _ := w.call("GET", "/inbox/now", nil)

	app, code := w.ask()
	if got := w.names(); len(got) != 1 {
		t.Errorf("asking alone made a token: %v", got)
	}
	if _, page, _ := w.call("GET", "/inbox/", nil); !strings.Contains(page, bar) || strings.Contains(page, code) {
		t.Errorf("the inbox has to ask for the code, and not to tell it:\n%s", page)
	}
	if _, now, _ := w.call("GET", "/inbox/now", nil); now == before {
		t.Error("an open page cannot tell that a browser waits")
	}

	// Neither the browser itself nor a stranger can say yes, and a guess does nothing.
	for name, cookies := range map[string][]*http.Cookie{"itself": app, "a stranger": nil} {
		w.cookies = cookies
		if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}}); status != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, status)
		}
	}
	w.cookies = safari
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}}, "Origin", "http://evil.example"); status != http.StatusForbidden {
		t.Errorf("another page: %d", status)
	}
	if status, page, _ := w.call("POST", "/inbox/approve", url.Values{"code": {"12"}}); status != http.StatusNotFound || !strings.Contains(page, "No browser shows this code") {
		t.Errorf("a wrong code: %d\n%s", status, page)
	}
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}, "device": {"my phone"}}); status != http.StatusBadRequest {
		t.Errorf("a bad name: %d", status)
	}

	if status, _, header := w.call("POST", "/inbox/approve", url.Values{"code": {code}}); status != http.StatusSeeOther || header.Get("Location") != "/inbox/?connected" {
		t.Errorf("the right code: %d %v", status, header)
	}
	if _, page, _ := w.call("GET", "/inbox/?connected", nil); !strings.Contains(page, "The other browser is connected") || strings.Contains(page, bar) {
		t.Errorf("after that:\n%s", page)
	}
	for name, cookies := range map[string][]*http.Cookie{"the new browser": app, "the old one": safari} {
		w.cookies = cookies
		if status, _, _ := w.call("GET", "/inbox/", nil); status != http.StatusOK {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}}); status != http.StatusNotFound {
		t.Errorf("the code works twice: %d", status)
	}

	// One more on the same device takes nobody's place, and both share its messages.
	_, code = w.ask()
	w.call("POST", "/inbox/approve", url.Values{"code": {strings.ReplaceAll(code, " ", "")}})
	_, code = w.ask()
	w.call("POST", "/inbox/approve", url.Values{"code": {code}, "device": {" iPad"}})
	if got := w.names(); !slices.Equal(got, []string{"ipad-browser", "iphone-browser", "iphone-browser-2", "iphone-browser-3"}) {
		t.Errorf("the browsers are %v", got)
	}
	w.cookies = app
	if w.call("GET", "/inbox/messages", nil); w.phone.name != "iphone" {
		t.Errorf("its messages are those of %q", w.phone.name)
	}
}

func TestAsking(t *testing.T) {
	w := newWorld(t)
	w.connect("iphone")
	if _, _, header := w.call("POST", "/inbox/ask", nil); header.Get("Set-Cookie") != "" {
		t.Error("a connected browser lost its cookie by asking")
	}
	connected := w.cookies

	app, code := w.ask()
	w.cookies = app
	if _, _, header := w.call("POST", "/inbox/ask", nil); header.Get("Set-Cookie") != "" {
		t.Error("a second tap changes the code")
	}
	w.now = w.now.Add(askLasts + time.Second)
	if _, page, _ := w.call("GET", "/inbox/", nil); !strings.Contains(page, "Get a code") {
		t.Errorf("an old code is still there:\n%s", page)
	}
	w.cookies = connected
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}}); status != http.StatusNotFound {
		t.Errorf("an old code: %d", status)
	}

	// However many ask, only the newest are kept.
	_, first := w.ask()
	for range maxAsks {
		_, code = w.ask()
	}
	if len(w.inbox.asks.open) != maxAsks {
		t.Errorf("%d wait", len(w.inbox.asks.open))
	}
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {first}}); status != http.StatusNotFound {
		t.Errorf("the oldest code: %d", status)
	}
	if status, _, _ := w.call("POST", "/inbox/approve", url.Values{"code": {code}}); status != http.StatusSeeOther {
		t.Errorf("the newest code: %d", status)
	}
}

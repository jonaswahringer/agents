package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRelay(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Without this header, Go's registry asks the address in a module's name.
		if goes := !strings.HasPrefix(r.URL.Path, "/pypi/") && !strings.HasPrefix(r.URL.Path, "/files/"); goes != (r.Header.Get("Disable-Module-Fetch") == "true") {
			t.Errorf("%s: fetching new modules is not turned off for Go, or is for PyPI", r.URL.Path)
		}
		switch r.URL.Path {
		case "/proxy/gone":
			http.Error(w, "no such module", http.StatusGone)
		case "/proxy/large.zip":
			http.Redirect(w, r, "/storage/large.zip", http.StatusFound)
		case "/pypi/simple/x/":
			io.WriteString(w, r.Header.Get("Accept")+` <a href="https://files.pythonhosted.org/packages/x.whl">`)
		default:
			io.WriteString(w, r.URL.EscapedPath())
		}
	}))
	defer upstream.Close()
	rl := &Relay{from: map[string]string{
		Go: upstream.URL + "/proxy/", checksums: upstream.URL + "/sums/", PyPI: upstream.URL + "/pypi/", pypiFiles: upstream.URL + "/files/",
	}}
	for _, tc := range []struct {
		method, path string
		code         int
		want         string
	}{
		{"GET", "/go/github.com/!burnt/x/@v/list", 200, "/proxy/github.com/!burnt/x/@v/list"},
		{"GET", "/go/large.zip", 200, "/storage/large.zip"},
		{"GET", "/go/gone", 410, "no such module\n"}, // Go looks elsewhere then
		{"GET", "/go/sumdb/sum.golang.org/supported", 200, ""},
		{"GET", "/go/sumdb/sum.golang.org/lookup/x@v1", 200, "/sums/lookup/x@v1"},
		{"GET", "/pypi/simple/x/", 200, `text/html <a href="/pypi-files/packages/x.whl">`},
		{"GET", "/pypi-files/packages/x.whl", 200, "/files/packages/x.whl"},
		{"POST", "/pypi/simple/x/", 404, "404 page not found\n"},
		{"GET", "/else/x", 404, "404 page not found\n"},
		{"GET", "/", 404, "404 page not found\n"},
	} {
		r, w := httptest.NewRequest(tc.method, tc.path, nil), httptest.NewRecorder()
		r.Header.Set("Accept", "text/html")
		rl.ServeHTTP(w, r)
		if w.Code != tc.code || w.Body.String() != tc.want {
			t.Errorf("%s %s: got %d %q, want %d %q", tc.method, tc.path, w.Code, w.Body, tc.code, tc.want)
		}
	}
}

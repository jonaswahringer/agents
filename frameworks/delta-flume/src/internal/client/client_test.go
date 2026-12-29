package client

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
)

// TestWhatIsARefusal: a node says something again unless the server refused it.
func TestWhatIsARefusal(t *testing.T) {
	for code, want := range map[int]bool{400: true, 403: true, 404: true, 409: true, 401: false, 500: false, 502: false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			w.Write([]byte(`{"error":"the database is locked"}`))
		}))
		c, err := New(server.URL, "x")
		if err != nil {
			t.Fatal(err)
		}
		err = c.Done(t.Context(), api.Run{})
		server.Close()
		refused := (*Refused)(nil)
		if errors.As(err, &refused) != want || !strings.Contains(err.Error(), "locked") {
			t.Errorf("%d: got %v, want a refusal: %v", code, err, want)
		}
	}
}

// TestWhatIsWrong: a person can tell from the error what to look at.
func TestWhatIsWrong(t *testing.T) {
	answers := func(code int) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			io.WriteString(w, `{"from":"something else"}`)
		}))
		t.Cleanup(server.Close)
		return server.URL
	}
	off := httptest.NewServer(nil)
	off.Close()
	for _, tc := range []struct{ server, says string }{
		{off.URL, "start it with: delta-flume serve"},
		{"http://no-such-computer.invalid:7420", "same private network"},
		{answers(http.StatusBadGateway), "not running"},
		{answers(http.StatusNotFound), "older one than this program"},
		{answers(http.StatusOK), "not a delta-flume server"},
		{answers(http.StatusTeapot), "is that the address of delta-flume?"},
	} {
		c, err := New(tc.server, "x")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Me(t.Context()); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: got %v, want %q", tc.server, err, tc.says)
		}
	}
}

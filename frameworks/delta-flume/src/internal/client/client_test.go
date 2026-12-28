package client

import (
	"errors"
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

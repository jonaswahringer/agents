package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/client"
)

func TestCompareVersions(t *testing.T) {
	defer func(real string) { version = real }(version)
	for _, tc := range []struct{ ours, theirs, want string }{
		{"0.1.9", "0.1.9", "ok  version 0.1.9"},
		{"0.1.9", "0.1.10", "!!  version this computer has 0.1.9, the server 0.1.10; run: delta-flume update"},
		{"0.2.0", "0.1.10", "!!  version this computer has 0.2.0, the server only 0.1.10; " + updateThere},
		{"0.1.9", "", "!!  version the server is older than this computer; " + updateThere},
		{fromSource, "0.1.9", ""},
		{"0.1.9", fromSource, ""},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.theirs == "" { // it does not know the question
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, `{"version":"`+tc.theirs+`"}`)
		}))
		c, err := client.New(server.URL, "x")
		if err != nil {
			t.Fatal(err)
		}
		version = tc.ours
		if got, err := compareVersions(t.Context(), c); got != tc.want || err != nil {
			t.Errorf("%s with %s: got %q, %v, want %q", tc.ours, tc.theirs, got, err, tc.want)
		}
		server.Close()
	}
}

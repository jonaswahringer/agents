package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
)

// TestServeFinishesWhatItHas stops the server while it works on a request.
func TestServeFinishesWhatItHas(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() {
		served <- Serve(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			stop()
			// The server has stopped listening once nobody can connect.
			for {
				conn, err := net.Dial("tcp", listener.Addr().String())
				if err != nil {
					break
				}
				conn.Close()
			}
			io.WriteString(w, "finished")
		}))
	}()
	answer, err := http.Get("http://" + listener.Addr().String())
	if err != nil {
		t.Fatalf("the caller got no answer: %v", err)
	}
	defer answer.Body.Close()
	if body, err := io.ReadAll(answer.Body); string(body) != "finished" || err != nil {
		t.Errorf("the caller got %q, %v", body, err)
	}
	if err := <-served; err != nil {
		t.Error(err)
	}
}

package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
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

func TestListenStaysPrivate(t *testing.T) {
	for _, address := range []string{"0.0.0.0:0", "[::]:0", ":0", "8.8.8.8:0", "100.128.0.1:0", "localhost:0", "example.com:0", "127.0.0.1"} {
		if l, err := Listen(address); err == nil {
			l.Close()
			t.Errorf("it listens on %s", address)
		}
	}
	l, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	// This machine does not have these addresses, so they fail later on.
	for _, address := range []string{"100.64.3.2:0", "10.255.255.1:0", "[fd7a:115c:a1e0::9]:0"} {
		if l, err := Listen(address); err == nil {
			l.Close()
		} else if strings.Contains(err.Error(), "private network") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

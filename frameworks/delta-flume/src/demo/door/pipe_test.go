package door

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// TestNothingIsCutOff opens many connections at once, each for one large
// answer and closed by the door right after it.
func TestNothingIsCutOff(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 300_000)
	node := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(big) })
	d := New(nil, nil, node, io.Discard)
	inside, outside := net.Pipe()
	go d.Answer(Pipe{outside, outside})
	const address = "127.0.0.1:39128"
	ready := make(chan struct{})
	go Link(address, Pipe{inside, inside}, func() { close(ready) })
	<-ready
	t.Cleanup(func() { inside.Close() })
	var all sync.WaitGroup
	for range 200 {
		all.Go(func() {
			conn, err := net.Dial("tcp", address)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			// More follows the request that the door never reads.
			io.WriteString(conn, "GET http://"+Node+"/ HTTP/1.1\r\nHost: "+Node+"\r\nConnection: close\r\n\r\nmore that nobody reads")
			answer, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Error(err)
				return
			}
			if got, err := io.ReadAll(answer.Body); err != nil || len(got) != len(big) {
				t.Errorf("%d bytes, %v", len(got), err)
			}
		})
	}
	all.Wait()
}

// TestConnectionsStayOpen asks twice on one encrypted connection through the
// pipe, with a pause, as npm does.
func TestConnectionsStayOpen(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "yes") }))
	defer upstream.Close()
	to, _ := url.Parse(upstream.URL)
	http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	ca, _ := NewAuthority()
	d := New(ca, []Rule{{Host: "registry.example", Allow: []string{"GET /**"}, Upstream: to}}, nil, io.Discard)
	inside, outside := net.Pipe()
	go d.Answer(Pipe{outside, outside})
	const address = "127.0.0.1:39129"
	ready := make(chan struct{})
	go Link(address, Pipe{inside, inside}, func() { close(ready) })
	<-ready
	t.Cleanup(func() { inside.Close() })
	trusted := x509.NewCertPool()
	trusted.AppendCertsFromPEM(ca.PEM)
	opened := 0
	client := &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: address}), TLSClientConfig: &tls.Config{RootCAs: trusted},
		DialContext: func(ctx context.Context, n, a string) (net.Conn, error) {
			opened++
			return new(net.Dialer).DialContext(ctx, n, a)
		},
	}}
	for range 5 {
		answer, err := client.Get("https://registry.example/x")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, answer.Body)
		answer.Body.Close()
		time.Sleep(20 * time.Millisecond)
	}
	if opened != 1 {
		t.Fatalf("%d connections for 5 requests", opened)
	}
}

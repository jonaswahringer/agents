package door

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// A stream that the door has closed stays in yamux until the sandbox closes it
// too, or for five minutes. It still takes a whole window, and it no longer
// counts against maxConnections.
func TestAttack2ClosedStreamsStay(t *testing.T) {
	node := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	d := New(nil, nil, node, io.Discard)
	inR, outW := io.Pipe()
	outR, inW := io.Pipe()
	go io.Copy(io.Discard, outR)
	ended := make(chan error, 1)
	go func() { ended <- d.Answer(Pipe{inR, inW}); inR.Close() }()
	defer outW.Close()
	before, routines := heap(), runtime.NumGoroutine()
	request := []byte("GET http://node.internal/ HTTP/1.1\r\nHost: node.internal\r\nConnection: close\r\n\r\n")
	junk := make([]byte, 256<<10-len(request))
	const streams = 5 * maxConnections
	start := time.Now()
	for i := range uint32(streams) {
		id := 2*i + 1
		outW.Write(frame(1, 1, id, 0))
		outW.Write(append(frame(0, 0, id, uint32(len(request))), request...))
		time.Sleep(time.Millisecond) // the door answers and closes
		outW.Write(append(frame(0, 0, id, uint32(len(junk))), junk...))
	}
	took := time.Since(start)
	time.Sleep(3 * time.Second)
	now := heap()
	select {
	case err := <-ended:
		t.Logf("the door ended the pipe: %v", err)
	default:
	}
	// A buffer can be twice its window. Open, closing and waiting streams may each
	// be maxConnections; more than that has no end.
	limit := uint64(3*maxConnections*512<<10>>20) + 20
	t.Logf("%d streams in %v hold %d MB, %d goroutines more", streams, took, now-before, runtime.NumGoroutine()-routines)
	if now > before+limit {
		t.Errorf("%d closed streams hold %d MB; a door with a limit holds at most %d MB", streams, now-before, limit)
	}
}

// slowHost takes requests and does not answer until the test ends.
func slowHost(t *testing.T) (*url.URL, *atomic.Int32) {
	hits, end := new(atomic.Int32), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		hits.Add(1)
		<-end
	}))
	t.Cleanup(func() { close(end); srv.Close() })
	u, _ := url.Parse(srv.URL)
	return u, hits
}

// The content of a request stays in memory until the model has answered, and
// nothing limits how many wait. Packed, 32 KB from the sandbox make 32 MB here.
func TestAttack2ContentStaysWhileTheModelThinks(t *testing.T) {
	up, hits := slowHost(t)
	_, _, a := inside(t, []Rule{{Host: "m.example", Allow: []string{"POST /v1/messages"}, Check: onlyClaude, Upstream: up}}, nil)
	var packed bytes.Buffer
	w := gzip.NewWriter(&packed)
	io.WriteString(w, `{"messages":[{"role":"user","content":"`)
	piece := bytes.Repeat([]byte("a"), 1<<20)
	for range 30 {
		w.Write(piece)
	}
	io.WriteString(w, `"}]}`)
	w.Close()
	before := heap()
	const requests = 12 // of the 256 that are possible
	for range requests {
		c := raw(t, a, "m.example")
		fmt.Fprintf(c, "POST /v1/messages HTTP/1.1\r\nHost: m.example\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n%s", packed.Len(), packed.Bytes())
	}
	for end := time.Now().Add(12 * time.Second); hits.Load() < requests && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	now := heap()
	t.Logf("%d KB sent by the sandbox, %d requests at the host", packed.Len()*requests>>10, hits.Load())
	if now > before+3*maxBody>>20 {
		t.Errorf("%d waiting requests hold %d MB, so %d would hold %d MB", requests, now-before, maxConnections, (now-before)/requests*maxConnections)
	}
}

// Two requests whose content never comes stop every other request, those
// without content too, for ever.
func TestAttack2TwoSlowRequestsStopAll(t *testing.T) {
	up, _ := recorder(t)
	_, _, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**", "POST /x"}, Upstream: up}}, nil)
	for range 2 {
		c := raw(t, a, "r.example")
		io.WriteString(c, "POST /x HTTP/1.1\r\nHost: r.example\r\nContent-Length: 10\r\n\r\n1")
	}
	time.Sleep(200 * time.Millisecond)
	if code, text := send(t, a, "r.example", "GET /y HTTP/1.1\r\nHost: r.example\r\n\r\n"); code != 200 {
		t.Errorf("a plain GET waits behind them: %d %s", code, text)
	}
}

// What the largest check costs, to see that the two at a time are bounded.
func TestAttack2Held_ManySmallObjects(t *testing.T) {
	body := append(append([]byte(`{"messages":[`), bytes.Repeat([]byte(`{"a":0},`), 249_000)...), []byte("0]}")...)
	before := heap()
	v, err := decode(body)
	now := heap()
	t.Logf("%d KB of JSON holds %d MB (%v)", len(body)>>10, now-before, err)
	if now-before > 256 {
		t.Errorf("%d MB", now-before)
	}
	runtime.KeepAlive(v)
}

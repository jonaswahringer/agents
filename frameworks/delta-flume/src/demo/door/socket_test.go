package door

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A service on this machine is one more place that the door reaches.
func TestSocket(t *testing.T) {
	at, err := os.MkdirTemp("/tmp", "door-*") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(at)
	listener, err := net.Listen("unix", filepath.Join(at, "s"))
	if err != nil {
		t.Fatal(err)
	}
	left := make(chan struct{})
	service := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text, _ := io.ReadAll(r.Body)
		w.Header().Set("Trailer", "Code")
		io.WriteString(w, r.Method+" "+r.Host+r.URL.RequestURI()+" "+string(text))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/stay" {
			<-r.Context().Done()
			close(left)
		}
		w.Header().Set("Code", "7")
	})}
	go service.Serve(listener)
	defer service.Close()
	client, log, _ := inside(t, []Rule{{Host: "x.internal", Socket: filepath.Join(at, "s")}, {Host: "gone.internal", Socket: filepath.Join(at, "no")}}, nil)
	ask := func(method, address, content string) (int, string, http.Header) {
		r, _ := http.NewRequest(method, address, strings.NewReader(content))
		answer, err := client.Do(r)
		if err != nil {
			return 0, err.Error(), nil
		}
		defer answer.Body.Close()
		text, _ := io.ReadAll(answer.Body)
		return answer.StatusCode, string(text), answer.Trailer
	}
	if code, text, trailer := ask("PUT", "http://x.internal/a?b=c%20d", "hello"); code != 200 || text != "PUT x.internal/a?b=c%20d hello" || trailer.Get("Code") != "7" {
		t.Errorf("%d %q %v", code, text, trailer)
	}
	for address, want := range map[string]string{
		"http://y.internal/": "only https", "http://node.internal/": "only https", "https://x.internal/": "Forbidden", "http://gone.internal/": "gone.internal does not answer",
	} {
		if code, text, _ := ask("GET", address, ""); code == 200 || !strings.Contains(text, want) || strings.Contains(text, at) {
			t.Errorf("%s: %d %q", address, code, text)
		}
	}
	if !strings.Contains(log.text(), `"path":"/a?b=c%20d","out":5,"result":"to this machine"`) {
		t.Errorf("the log is %s", log.text())
	}
	// The service hears when the program in the sandbox ends.
	answer, err := client.Get("http://x.internal/stay")
	if err != nil {
		t.Fatal(err)
	}
	answer.Body.Close()
	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Error("the service does not hear that nobody listens any more")
	}
}

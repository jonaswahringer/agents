package session_test

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// TestMicrosandboxDoor uses a local image, the real link and flume binaries,
// and a stand-in node. It needs no registry, model or account.
func TestMicrosandboxDoor(t *testing.T) {
	image := os.Getenv("DEMO_IMAGE")
	if image == "" {
		t.Skip("set DEMO_IMAGE and PARTS to try a local image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	tool := box.Tools["microsandbox"]
	name := "demo-" + strings.ToLower(rand.Text()[:12])
	var calls atomic.Int32
	node := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/done" || r.Header.Get("Authorization") != "Bearer decoy" {
			http.Error(w, "unexpected request", http.StatusForbidden)
			return
		}
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	way := session.Way{Node: node, Log: io.Discard}
	s, err := session.Open(ctx, tool, name, box.Spec{Image: image, CPUs: 1, MemoryMB: 384}, way)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Remove(); err != nil {
			t.Error(err)
		}
		left, err := tool.List(ctx)
		if err != nil || slices.Contains(left, name) {
			t.Errorf("check removal of %s: still listed=%v, error=%v", name, slices.Contains(left, name), err)
		}
	}()
	run := func(line string, want int32) {
		t.Helper()
		out, code, err := s.Sh(ctx, line, "DELTA_FLUME_PASS=decoy")
		if err != nil || code != 0 {
			t.Fatalf("exit %d, error %v: %s", code, err, out)
		}
		t.Log(strings.TrimSpace(out))
		if n := calls.Load(); n != want {
			t.Fatalf("got %d authenticated calls, want %d", n, want)
		}
	}
	run("set -e; uname -m; id; test $(id -u) != 0; test ! -e /work/marker; echo saved > /work/marker; flume done", 1)
	if err := s.Sleep(ctx); err != nil {
		t.Fatal(err)
	}
	awake, err := tool.Awake(ctx)
	if err != nil || slices.Contains(awake, name) {
		t.Fatalf("check sleep of %s: still running=%v, error=%v", name, slices.Contains(awake, name), err)
	}
	next, err := session.Wake(ctx, tool, name, way)
	if err != nil {
		t.Fatal(err)
	}
	s = next
	run(`test "$(cat /work/marker)" = saved && flume done`, 2)
}

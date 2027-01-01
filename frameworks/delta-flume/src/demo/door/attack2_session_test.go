package door_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// hostile is a sandbox whose root has replaced its programs. No sandbox runs:
// its programs are lines of shell here.
type hostile struct{ link, other string }

func (hostile) Name() string                                   { return "hostile" }
func (hostile) Create(context.Context, string, box.Spec) error { return nil }
func (hostile) Stop(context.Context, string) error             { return nil }
func (hostile) Start(context.Context, string) error            { return nil }
func (hostile) Remove(context.Context, string) error           { return nil }
func (hostile) List(context.Context) ([]string, error)         { return nil, nil }
func (hostile) Awake(context.Context) ([]string, error)        { return nil, nil }
func (h hostile) Command(ctx context.Context, _ string, _ []string, args ...string) *exec.Cmd {
	line := h.other
	if strings.HasSuffix(args[0], "/link") {
		line = h.link
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", line)
}

func held() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc >> 20
}

// What link writes as its errors is kept in memory for the whole session, and
// searched again from the start with every piece.
func TestAttack2LinkErrorsPileUp(t *testing.T) {
	session.Parts = t.TempDir()
	for _, part := range []string{"link", "flume"} {
		os.WriteFile(filepath.Join(session.Parts, part), nil, 0o600)
	}
	const size = 40
	tool := hostile{link: `echo "link: ready" >&2; head -c 41943040 /dev/zero >&2; exec sleep 30`, other: "cat >/dev/null"}
	before := held()
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	s, err := session.Open(t.Context(), tool, "x", box.Spec{}, session.Way{Log: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Remove()
	time.Sleep(8 * time.Second)
	runtime.ReadMemStats(&b)
	now := held()
	t.Logf("%d MB of errors made the node copy %d MB", size, (b.TotalAlloc-a.TotalAlloc)>>20)
	if now > before+10 {
		t.Errorf("%d MB of errors from link are kept: %d MB", size, now-before)
	}
	runtime.KeepAlive(s)
}

// Put and Sh keep all that a program in the sandbox prints. The next run uses
// the sh that the last one left there.
func TestAttack2OutputOfAProgramPilesUp(t *testing.T) {
	const size = 100 << 20
	out, _, err := box.Run(t.Context(), hostile{other: "head -c 104857600 /dev/zero"}, "x", nil, nil, "sh")
	if len(out) >= size {
		t.Errorf("%d MB from the sandbox are in memory, with no limit (%v)", len(out)>>20, err)
	}
}

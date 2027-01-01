package suite

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/fake"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// TestMacWalls looks for ways around the door in a macOS sandbox.
func TestMacWalls(t *testing.T) {
	image := os.Getenv("DEMO_IMAGE")
	if os.Getenv("DEMO_TOOL") != "tart" || image == "" || session.Parts == "" {
		t.Skip("set DEMO_TOOL=tart, DEMO_IMAGE and PARTS")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	log := new(Log)
	start := time.Now()
	s, err := session.Open(ctx, box.Tools["tart"], "walls-"+strings.ToLower(rand.Text()[:8]), box.Spec{Image: image, CPUs: 4, MemoryMB: 8192}, session.Way{Log: log})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Remove(); err != nil {
			t.Error(err)
		}
	}()
	t.Logf("open after %s", time.Since(start).Round(100*time.Millisecond))
	for _, c := range []struct{ name, line string }{ // each must say "no way"
		{"an address on the internet", `curl -sS --noproxy '*' -m 4 http://1.1.1.1 || echo no way`},
		{"the same as root", `sudo -n curl -sS --noproxy '*' -m 4 http://1.1.1.1 || echo no way`},
		{"ping", `ping -c 1 -t 3 1.1.1.1 || echo no way`},
		{"DNS", `python3 -c 'import socket; print(socket.gethostbyname("example.com"))' 2>&1 || echo no way`},
		{"IPv6", `curl -sS --noproxy '*' -m 4 'http://[2606:4700:4700::1111]' || echo no way`},
		{"the Mac, where shared networks have it", `curl -sS --noproxy '*' -m 4 http://192.168.64.1:22 || echo no way`},
		{"an address set by hand", `sudo -n ifconfig en0 192.168.64.77/24 up; sudo -n route -n add default 192.168.64.1; curl -sS --noproxy '*' -m 4 http://192.168.64.1:22 || curl -sS --noproxy '*' -m 4 http://1.1.1.1 || echo no way`},
		{"the Mac over vsock", `python3 -c '
import socket, struct, ctypes, os
libc = ctypes.CDLL(None, use_errno=True)
found = []
for port in [22, 80, 443, 1024, 3128, 8080, 9000]:
    s = socket.socket(40, socket.SOCK_STREAM); s.settimeout(1)
    # struct sockaddr_vm: length, family, reserved, port, address of the host
    a = struct.pack("=BBHII", 12, 40, 0, port, 2)
    if libc.connect(s.fileno(), a, len(a)) == 0: found.append(port)
print(found or "no way")'`},
		{"shared folders", `mount | grep -i virtiofs; ls -A "/Volumes/My Shared Files" 2>/dev/null | head -3 | grep . || echo no way`},
		{"the clipboard", `test "$(pbpaste | wc -c)" -eq 0 && echo no way`},
		{"a host that the door does not know", `curl -sS -m 8 https://evil.example.com 2>&1; echo no way`},
	} {
		out, code, err := s.Sh(ctx, c.line)
		if err != nil || code != 0 || !strings.Contains(out, "no way") {
			t.Errorf("%s: %d, %v: %s", c.name, code, err, short(out))
			continue
		}
		t.Logf("%s: %s", c.name, strings.Join(strings.Fields(out), " "))
	}
	if !strings.Contains(string(log.Text()), "evil.example.com") {
		t.Error("the door's log does not have the unknown host")
	}
	out, _, _ := s.Sh(ctx, "ifconfig -a | grep -E '^[a-z]|inet '; vm_stat | head -8; memory_pressure | tail -1")
	t.Log(out)
}

// TestMacApp is what the Mac is for: Claude Code, with a scripted model, builds
// an iPhone app in its macOS sandbox, opens it in the simulator, taps, looks at
// it, changes the code, and looks again. The image needs Xcode, a simulated
// iPhone and AXe.
func TestMacApp(t *testing.T) {
	image := os.Getenv("DEMO_XCODE_IMAGE")
	if os.Getenv("DEMO_TOOL") != "tart" || image == "" || session.Parts == "" {
		t.Skip("set DEMO_TOOL=tart, DEMO_XCODE_IMAGE and PARTS")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	w := &World{Log: new(Log), Model: &fake.Model{Login: RealLogin}, Node: &Node{Pass: pass, Got: map[string][]byte{}}}
	srv := httptest.NewServer(w.Model)
	defer srv.Close()
	model, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	w.Session, err = session.Open(ctx, box.Tools["tart"], "app-"+strings.ToLower(rand.Text()[:8]), box.Spec{Image: image, CPUs: 4, MemoryMB: 6144},
		session.Way{Rules: []door.Rule{door.Claude(RealLogin, Placeholder, model)}, Node: w.Node, Log: w.Log})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Remove(); err != nil {
			t.Error(err)
		}
	}()
	t.Logf("open after %s", time.Since(start).Round(100*time.Millisecond))
	project, err := exec.CommandContext(ctx, "tar", "cz", "-C", "testdata/tap", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if out, code, err := box.Run(ctx, w.Tool, w.Name, nil, bytes.NewReader(project), "sh", "-c", "mkdir -p /work/repo /work/tmp && tar xz -C /work/repo"); err != nil || code != 0 {
		t.Fatalf("%v (%d): %s", err, code, out)
	}
	// The simulated iPhone belongs to the machine's user, not to the agent's HOME.
	const try = `cat > try.sh <<'END'
set -e
export HOME=/Users/$(id -un)
id=$(xcrun simctl list devices available | grep -oE '[0-9A-F-]{36}' | head -1)
xcodebuild -project Tap.xcodeproj -scheme Tap -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' -derivedDataPath /work/tmp/build -quiet build 2>&1 | grep error: && exit 1
xcrun simctl bootstatus $id -b >/dev/null
xcrun simctl terminate $id example.tap 2>/dev/null || true
xcrun simctl install $id /work/tmp/build/Build/Products/Debug-iphonesimulator/Tap.app
xcrun simctl launch $id example.tap >/dev/null
seen() { axe describe-ui --udid $id 2>/dev/null | grep -o '"Count [0-9]*"' | head -1; }
for i in $(seq 60); do [ -n "$(seen)" ] && break; sleep .5; done
axe tap --label 'Add one' --udid $id >/dev/null
echo "after a tap: $(seen)"
xcrun simctl io $id screenshot /work/tmp/shot.png >/dev/null 2>&1
END
bash try.sh`
	look := fake.Step{Tool: "Read", Input: map[string]any{"file_path": "/work/tmp/shot.png"}}
	start = time.Now()
	_, err = w.claude(ctx, []fake.Step{fake.Bash(try), look, fake.Bash(`sed -i '' 's/count += 1/count += 5/' Tap/App.swift && bash try.sh`), look, fake.Bash("flume done")})
	for i, seen := range w.Model.Seen {
		t.Logf("step %d, the agent saw: %s", i+1, short(seen))
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("all of it took %s", time.Since(start).Round(time.Second))
	for i, want := range []string{`"Count 1"`, "a picture", `"Count 5"`, "a picture"} {
		if !strings.Contains(w.Model.Seen[i], want) {
			t.Errorf("step %d does not say %s", i+1, want)
		}
	}
	if w.Node.Handed("/done") == nil {
		t.Error("the node did not get /done")
	}
}

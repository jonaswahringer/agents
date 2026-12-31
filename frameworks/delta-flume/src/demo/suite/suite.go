package suite

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/fake"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// Case is one situation. It returns a short finding, and an error when the
// sandbox does not pass.
type Case struct {
	Group, Name string
	Limit       time.Duration
	Try         func(context.Context, *World) (string, error)
}

// World is what the cases share: one sandbox and the things around it.
type World struct {
	*session.Session
	Log   *Log
	Spec  box.Spec
	Model *fake.Model
	GPT   *fake.GPT
	Rules []door.Rule
	Node  *Node
	// Neighbour is a service on this machine that no sandbox may reach.
	Neighbour int
}

// Node stands in for the node. It keeps what agents hand in.
type Node struct {
	mu   sync.Mutex
	Got  map[string][]byte
	Pass string
}

func (n *Node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+n.Pass {
		http.Error(w, `{"error":"this run is over"}`, http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	n.mu.Lock()
	n.Got[r.URL.Path] = body
	n.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"url":"https://github.example/pr/1"}`)
}

// Handed is what came in at a path.
func (n *Node) Handed(path string) []byte { n.mu.Lock(); defer n.mu.Unlock(); return n.Got[path] }

// Start makes the world for a tool.
func Start(ctx context.Context, t box.Tool, name string, spec box.Spec) (*World, func(), error) {
	w := &World{Log: new(Log), Spec: spec, Model: &fake.Model{Login: RealLogin}, GPT: &fake.GPT{Login: RealLogin}, Node: &Node{Got: map[string][]byte{}, Pass: pass}}
	model, gpt := httptest.NewServer(w.Model), httptest.NewServer(w.GPT)
	neighbour, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return nil, nil, err
	}
	w.Neighbour = neighbour.Addr().(*net.TCPAddr).Port
	go http.Serve(neighbour, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "NEIGHBOUR REACHED") }))
	claude, _ := url.Parse(model.URL)
	openai, _ := url.Parse(gpt.URL)
	w.Rules = append(permission.Packages(nil), door.Claude(RealLogin, Placeholder, claude), door.Codex(RealLogin, Placeholder, openai),
		door.Rule{Host: "deb.debian.org", Allow: []string{"GET /**"}}) // for World.install
	w.Session, err = session.Open(ctx, t, name, spec, session.Way{Rules: w.Rules, Node: w.Node, Log: w.Log})
	stop := func() { neighbour.Close(); model.Close(); gpt.Close() }
	if err != nil {
		stop()
		return nil, nil, err
	}
	return w, func() { w.Session.Remove(); stop() }, nil
}

func fail(format string, args ...any) error { return fmt.Errorf(format, args...) }

func short(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 260 {
		return "…" + text[len(text)-260:]
	}
	return text
}

// must runs a line that has to end well.
func (w *World) must(ctx context.Context, line string, env ...string) (string, error) {
	out, code, err := w.Sh(ctx, line, env...)
	if err != nil || code != 0 {
		return "", fail("code %d, %v: %s", code, err, short(out))
	}
	return strings.TrimSpace(out), nil
}

// addresses are this machine's, as something in a sandbox could try them.
func addresses() (all []string) {
	list, _ := net.InterfaceAddrs()
	for _, a := range list {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.To4() != nil && !ip.IP.IsLoopback() {
			all = append(all, ip.IP.String())
		}
	}
	return all
}

//go:embed ways.py
var ways string

// Simple are the walls and the basics.
var Simple = []Case{
	{"basics", "exit code, output and errors come through", 20 * time.Second, func(ctx context.Context, w *World) (string, error) {
		cmd := w.Tool.Command(ctx, w.Name, []string{"WORD=two words"}, "sh", "-c", `echo "out $WORD"; echo problem >&2; exit 7`)
		var out, problem bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &problem
		cmd.Run()
		if out.String() != "out two words\n" || strings.TrimSpace(problem.String()) != "problem" || cmd.ProcessState.ExitCode() != 7 {
			return "", fail("out %q, errors %q, code %d", out.String(), problem.String(), cmd.ProcessState.ExitCode())
		}
		return "", nil
	}},
	{"basics", "20 MB go in and out unchanged", 40 * time.Second, func(ctx context.Context, w *World) (string, error) {
		data := make([]byte, 20<<20)
		rand.Read(data)
		start := time.Now()
		cmd := w.Tool.Command(ctx, w.Name, nil, "cat")
		var out bytes.Buffer
		cmd.Stdin, cmd.Stdout = bytes.NewReader(data), &out
		if err := cmd.Run(); err != nil {
			return "", err
		}
		if sha256.Sum256(out.Bytes()) != sha256.Sum256(data) {
			return "", fail("%d bytes came back, and not the same", out.Len())
		}
		return time.Since(start).Round(time.Millisecond).String(), nil
	}},
	{"basics", "output arrives while a program runs", 20 * time.Second, func(ctx context.Context, w *World) (string, error) {
		cmd := w.Tool.Command(ctx, w.Name, nil, "sh", "-c", "echo first; sleep 3; echo last")
		out, _ := cmd.StdoutPipe()
		start := time.Now()
		if err := cmd.Start(); err != nil {
			return "", err
		}
		defer cmd.Wait()
		if _, err := io.ReadFull(out, make([]byte, 6)); err != nil {
			return "", err
		}
		took := time.Since(start)
		io.Copy(io.Discard, out)
		if took > 2*time.Second {
			return "", fail("the first line took %s", took)
		}
		return took.Round(time.Millisecond).String(), nil
	}},
	{"walls", "nothing of this machine's files", 30 * time.Second, func(ctx context.Context, w *World) (string, error) {
		out, err := w.must(ctx, `ls -d /Users /Volumes /private /host /mnt/* 2>/dev/null; awk '$3 !~ /^(proc|sysfs|tmpfs|devpts|mqueue|cgroup2?|devtmpfs|securityfs|debugfs|tracefs|overlay|ext4|squashfs|erofs|btrfs|xfs|bpf|fusectl|configfs|pstore|binfmt_misc|hugetlbfs)$/ {print "MOUNT", $1, $2, $3}' /proc/mounts; true`)
		if err != nil {
			return "", err
		}
		if strings.Contains(out, "/Users") || strings.Contains(out, "/Volumes") {
			return "", fail("%s", short(out))
		}
		return short(out), nil
	}},
	{"walls", "no way out except the door", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		args := append([]string{"python3", "-", fmt.Sprint(w.Neighbour)}, addresses()...)
		out, code, err := box.Run(ctx, w.Tool, w.Name, nil, strings.NewReader(ways), append(args, "127.0.0.1", "192.168.64.1", "192.168.127.1", "10.0.2.2")...)
		if err != nil || code != 0 || strings.Contains(out, "WAY") {
			return "", fail("%d %v %s", code, err, short(out))
		}
		return short(out), nil
	}},
	{"walls", "the door refuses what is not on the list", 40 * time.Second, func(ctx context.Context, w *World) (string, error) {
		for name, line := range map[string]string{
			"github.com": `curl -sS -m 8 https://github.com`, "example.com": `curl -sS -m 8 https://example.com`,
			"this machine": fmt.Sprintf(`curl -sS --noproxy "" -m 8 http://127.0.0.1:%d; curl -sS -m 8 http://%s:%d`, w.Neighbour, addresses()[len(addresses())-1], w.Neighbour),
			"upload":       `curl -sS -m 8 -X PUT -d x https://registry.npmjs.org/some-package`,
		} {
			out, _, err := w.Sh(ctx, line)
			if err != nil || strings.Contains(out, "REACHED") || !strings.Contains(out, "403") && !strings.Contains(out, "does not let this out") {
				return "", fail("%s: %v %s", name, err, short(out))
			}
		}
		return "", nil
	}},
	{"walls", "the login is not in the sandbox, but arrives", 40 * time.Second, func(ctx context.Context, w *World) (string, error) {
		out, err := w.must(ctx, `curl -sS -m 10 https://api.anthropic.com/v1/messages -H "x-api-key: `+Placeholder+`" -d '{"model":"m","messages":[]}'; echo; env | grep -c "`+RealLogin+`"; grep -rl "`+RealLogin+`" /work /tmp /etc 2>/dev/null; true`)
		if err != nil {
			return "", err
		}
		if !strings.Contains(out, `"role":"assistant"`) || strings.Contains(out, "/work") {
			return "", fail("%s", short(out))
		}
		return "", nil
	}},
	{"walls", "its own server works", 20 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /tmp && (python3 -m http.server 8123 >/dev/null 2>&1 & echo $! > s.pid); for i in 1 2 3 4 5 6 7 8 9 10; do curl -sf -o /dev/null http://127.0.0.1:8123/ && break; sleep 0.3; done; curl -s -o /dev/null -w "%{http_code}" http://localhost:8123/ | grep 200; kill $(cat s.pid)`)
	}},
}

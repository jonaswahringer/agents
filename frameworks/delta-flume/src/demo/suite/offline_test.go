package suite

import (
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/fake"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// TestOfflineAgent runs one real CLI with a scripted provider and a cached
// public package. No checkout, git credentials, registry login or model key.
func TestOfflineAgent(t *testing.T) {
	agent := os.Getenv("DEMO_AGENT")
	if agent == "" {
		t.Skip("set DEMO_AGENT, DEMO_IMAGE, DEMO_NPM_ARCHIVE and PARTS")
	}
	if agent != "claude" && agent != "codex" {
		t.Fatal("DEMO_AGENT must be claude or codex")
	}
	image := os.Getenv("DEMO_IMAGE")
	if image == "" || session.Parts == "" {
		t.Fatal("set DEMO_IMAGE and PARTS")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := &World{Log: new(Log), Model: &fake.Model{Login: RealLogin}, GPT: &fake.GPT{Login: RealLogin}, Node: &Node{Pass: pass, Got: map[string][]byte{}}}
	local := func(h http.Handler) *url.URL {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		u, err := url.Parse(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	npm, requests := npmFixture(t)
	all := permission.Packages(nil)
	i := slices.IndexFunc(all, func(r door.Rule) bool { return r.Host == "registry.npmjs.org" })
	if i < 0 {
		t.Fatal("missing npm rule")
	}
	rule := all[i]
	rule.Upstream = local(npm)
	rules := []door.Rule{rule, door.Claude(RealLogin, Placeholder, local(w.Model)), door.Codex(RealLogin, Placeholder, local(w.GPT))}
	way := session.Way{Rules: rules, Node: w.Node, Log: w.Log}
	tool, spec := box.Tools["microsandbox"], box.Spec{Image: image, CPUs: 1, MemoryMB: 1024}
	if os.Getenv("DEMO_TOOL") == "tart" { // macOS needs more
		tool, spec = box.Tools["tart"], box.Spec{Image: image, CPUs: 4, MemoryMB: 8192}
	}
	name := "trial-" + strings.ToLower(rand.Text()[:12])
	var err error
	w.Session, err = session.Open(ctx, tool, name, spec, way)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Remove(); err != nil {
			t.Error(err)
		}
	}()
	run := func(line string) string {
		t.Helper()
		out, err := w.must(ctx, line)
		if err != nil {
			t.Fatalf("%v", err)
		}
		return out
	}
	t.Log(run("set -e; test $(id -u) != 0; mkdir -p /work/repo /work/tmp; cd /work/repo; echo '{\"name\":\"sample\",\"version\":\"1.0.0\",\"private\":true}' >package.json; node --version; npm --version; " + agent + " --version"))
	// A rejected request must appear in this phase's log, even on an offline host.
	deny := func() {
		t.Helper()
		before := len(w.Log.Text())
		run("if npm view --fetch-retries=0 --registry=https://blocked.invalid is-number >/dev/null 2>&1; then exit 1; fi")
		for _, e := range lines(w.Log.Text()[before:]) {
			if e.Host == "blocked.invalid:443" && strings.HasPrefix(e.Result, "refused") {
				return
			}
		}
		t.Fatal("no refusal from the door")
	}
	deny()
	const install = `npm install --fetch-retries=0 --no-audit --no-fund --ignore-scripts is-number@7.0.0 && node -e "if (!require('is-number')(42)) process.exit(1)" && flume done`
	var seen []string
	if agent == "claude" {
		_, err = w.claude(ctx, []fake.Step{fake.Bash(install)})
		seen = w.Model.Seen
	} else {
		run("set -e; mkdir -p /work/codex/home; cat > /work/codex/home/config.toml <<'END'\n" + codexConfig + "\nEND")
		err = w.runCodex(ctx, "codex exec --skip-git-repo-check", install)
		seen = w.GPT.Seen
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], "done; stop here") || requests.Load() == 0 {
		t.Fatalf("no successful install and hand-in: %s", short(strings.Join(seen, " ")))
	}
	if w.Node.Handed("/done") == nil {
		t.Fatal("node did not get /done")
	}
	t.Log("agent installed and used is-number and called flume done")
	if err := w.Sleep(ctx); err != nil {
		t.Fatal(err)
	}
	next, err := session.Wake(ctx, tool, name, way)
	if err != nil {
		t.Fatal(err)
	}
	w.Session = next
	deny()
	run(`set -e; cd /work/repo; node -e "if (!require('is-number')(42)) process.exit(1)"; npm view --cache=/work/after --fetch-retries=0 is-number@7.0.0 version | grep -Fx 7.0.0`)
	t.Log("after wake: dependency persisted, registry read worked and unknown host was refused")
}

func npmFixture(t *testing.T) (http.Handler, *atomic.Int32) {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("DEMO_NPM_ARCHIVE"))
	if err != nil {
		t.Fatal(err)
	}
	const integrity = "sha512-41Cifkg6e8TylSpdtTpeLVMqvSBEVzTttHvERD741+pnZ8ANv0004MRL43QKPDlK9cGvNp6NZWZUBlbGXYxxng=="
	sum := sha512.Sum512(data)
	if "sha512-"+base64.StdEncoding.EncodeToString(sum[:]) != integrity {
		t.Fatal("expected the public is-number 7.0.0 archive")
	}
	count := new(atomic.Int32)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /is-number", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"name":"is-number","dist-tags":{"latest":"7.0.0"},"versions":{"7.0.0":{"name":"is-number","version":"7.0.0","dist":{"integrity":%q,"tarball":"https://registry.npmjs.org/is-number/-/is-number-7.0.0.tgz"}}}}`, integrity)
	})
	mux.HandleFunc("GET /is-number/-/is-number-7.0.0.tgz", func(w http.ResponseWriter, r *http.Request) { count.Add(1); w.Write(data) })
	return mux, count
}

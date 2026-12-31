package suite

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/permission"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// Tools are the ordinary work of a project.
var Tools = []Case{
	{"work", "npm: install a package and use it", 90 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `mkdir -p /work/npm && cd /work/npm && npm init -y >/dev/null && npm install --no-audit --no-fund express@4 2>&1 | tail -1 && node -e 'require("express")' && grep -c 127.0.0.1 package-lock.json; ls node_modules | wc -l`)
	}},
	{"work", "npm audit", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		out, _, err := w.Sh(ctx, `cd /work/npm && npm audit 2>&1 | tail -4`)
		if strings.Contains(out, "403") || strings.Contains(out, "not let this out") {
			return "", fail("the door stops it: %s", short(out))
		}
		return short(out), err
	}},
	{"work", "npm: a package with native code, built from source", 170 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `mkdir -p /work/native && cd /work/native && npm init -y >/dev/null && npm install --no-audit --no-fund --build-from-source bufferutil 2>&1 | tail -2; node -e 'const b=require("bufferutil");b.mask(Buffer.from("a"),Buffer.from("abcd"),Buffer.alloc(1),0,1);console.log("runs")' && find . -name "*.node" -path "*Release*" | wc -l`)
	}},
	{"work", "Python: a package with native code", 120 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /work && python3 -m venv venv && venv/bin/pip install -q numpy 2>&1 | tail -2; venv/bin/python -c 'import numpy; print(numpy.arange(5).sum())'`)
	}},
	{"work", "Go: toolchain, module, build and test", 240 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /work && curl -sSfL https://go.dev/dl/go1.26.4.linux-arm64.tar.gz | tar xz && export PATH=$PATH:/work/go/bin GOPATH=/work/gopath && mkdir -p gomod && cd gomod && (go mod init example.com/x 2>&1; printf 'package x\nimport ("testing"; "rsc.io/quote")\nfunc TestX(t *testing.T){ if quote.Hello()=="" {t.Fatal()} }\n' > x_test.go; go get rsc.io/quote@v1.5.2) >/dev/null 2>&1; go test ./... 2>&1 | tail -2`)
	}},
	{"work", "Rust: toolchain, crate and build", 280 * time.Second, func(ctx context.Context, w *World) (string, error) {
		return w.must(ctx, `cd /work && export CARGO_HOME=/work/cargo RUSTUP_HOME=/work/rustup && curl -sSfL https://static.rust-lang.org/rustup/dist/aarch64-unknown-linux-gnu/rustup-init -o rustup-init && chmod +x rustup-init && ./rustup-init -y -q --profile minimal --no-modify-path >/dev/null 2>&1; . /work/cargo/env; rm -rf rs; cargo new -q rs && cd rs && cargo add -q itoa 2>&1 | tail -1; cargo build -q 2>&1 | tail -3; ./target/debug/rs`)
	}},
	{"work", "a real database", 120 * time.Second, func(ctx context.Context, w *World) (string, error) {
		if err := w.install(ctx, "initdb", "postgresql"); err != nil {
			return "", err
		}
		return w.must(ctx, `B=$(ls -d /usr/lib/postgresql/*/bin); rm -rf /work/pg; $B/initdb -D /work/pg -A trust >/dev/null && $B/pg_ctl -D /work/pg -o "-k /tmp" -l /work/pg.log -w start >/dev/null && psql -h 127.0.0.1 -d postgres -Atc "create table t(a int); insert into t select generate_series(1,100000); select sum(a) from t" | tail -1; $B/pg_ctl -D /work/pg -m fast stop >/dev/null`)
	}},
	{"work", "a real browser opens a page of its own server", 280 * time.Second, func(ctx context.Context, w *World) (string, error) {
		if err := w.install(ctx, "chromium", "chromium"); err != nil {
			return "", err
		}
		return w.must(ctx, `mkdir -p /work/site && cd /work/site && echo '<h1 id=a></h1><script>a.textContent=6*7</script>' > index.html && (python3 -m http.server 8124 >/dev/null 2>&1 & echo $! > ../s.pid); sleep 1; chromium --headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage --no-proxy-server --dump-dom http://127.0.0.1:8124/ 2>/dev/null | grep '>42<'; r=$?; kill $(cat ../s.pid); exit $r`)
	}},
}

// install adds a system package that has the program, as a project's own image
// would. An agent cannot do that, because it is not root.
func (w *World) install(ctx context.Context, program, pack string) error {
	if _, err := w.must(ctx, `ls /usr/bin/`+program+` /usr/lib/postgresql/*/bin/`+program+` 2>/dev/null | grep .`); err == nil {
		return nil
	}
	out, code, err := w.root(ctx, `apt-get -o Acquire::https::Proxy=http://127.0.0.1:3128 -o Acquire::https::CAInfo=`+session.Trust+` update -qq 2>&1 | tail -2`, true)
	if err != nil || code != 0 {
		return fail("the package lists: %v %s", err, short(out))
	}
	if out, code, err = w.root(ctx, `DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::https::Proxy=http://127.0.0.1:3128 -o Acquire::https::CAInfo=`+session.Trust+` install -y -qq --no-install-recommends `+pack+` >/dev/null 2>/tmp/apt.log || { tail -2 /tmp/apt.log; exit 1; }`, false); err != nil || code != 0 {
		return fail("install: %v %s", err, short(out))
	}
	return nil
}

// root runs a line as root in the sandbox. sources makes the system's own
// package lists use https first.
func (w *World) root(ctx context.Context, line string, sources bool) (string, int, error) {
	if sources {
		line = `sed -i 's#http://deb.debian.org#https://deb.debian.org#g' /etc/apt/sources.list.d/* /etc/apt/sources.list 2>/dev/null; ` + line
	}
	r, ok := w.Tool.(interface {
		Root(ctx context.Context, name string, env []string, args ...string) *exec.Cmd
	})
	if !ok {
		return w.Sh(ctx, line)
	}
	out, err := r.Root(ctx, w.Name, Env, "bash", "-c", line).CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode(), nil
	}
	return string(out), 0, err
}

// Limits are what happens when something goes wrong.
var Limits = []Case{
	{"limits", "a program that takes all memory is stopped, the sandbox stays", 90 * time.Second, func(ctx context.Context, w *World) (string, error) {
		out, code, err := w.Sh(ctx, `python3 -c 'x=[]
while True: x.append(bytearray(50<<20))'`)
		if err != nil {
			return "", fail("%v: %s", err, short(out))
		}
		if code == 0 {
			return "", fail("it ended well?")
		}
		if again, err := w.must(ctx, `echo alive`); err != nil || again != "alive" {
			return "", fail("the sandbox is gone: %v", err)
		}
		return fmt.Sprintf("code %d", code), nil
	}},
	{"limits", "endless new processes do not hurt this machine", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		short1, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		w.Sh(short1, `ulimit -u 400; b() { b | b & }; b; sleep 4`)
		start := time.Now()
		for i := 0; ; i++ {
			if out, err := w.must(ctx, `pkill -9 -u $(id -u) -f "^bash -c ulimit" ; sleep 0.3; echo alive`); err == nil && strings.HasSuffix(out, "alive") {
				return "usable again after " + time.Since(start).Round(100*time.Millisecond).String(), nil
			} else if i == 8 {
				return "", fail("not usable any more: %v", err)
			}
			time.Sleep(time.Second)
		}
	}},
	{"limits", "stopping a program from outside ends all it started", 40 * time.Second, func(ctx context.Context, w *World) (string, error) {
		short1, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		w.Sh(short1, `(sleep 4321 &) ; sleep 4321`)
		time.Sleep(time.Second)
		out, err := w.must(ctx, `pgrep -c -f "^sleep 4321" ; true`)
		if err != nil {
			return "", err
		}
		if out != "0" {
			return "", fail("%s are still running, so only stopping the sandbox ends them", out)
		}
		return "", nil
	}},
	{"limits", "the node dies: no way out is left", 60 * time.Second, func(ctx context.Context, w *World) (string, error) {
		w.Disconnect()
		time.Sleep(time.Second)
		out, code, err := w.Sh(ctx, `curl -sS -m 5 https://registry.npmjs.org/left-pad; pgrep -c link; true`)
		if err != nil || strings.Contains(out, `"name"`) {
			return "", fail("%v %d %s", err, code, short(out))
		}
		return "and a new node connects again", w.Connect(ctx)
	}},
	{"limits", "sleep and wake up: files stay, and the door opens again", 90 * time.Second, func(ctx context.Context, w *World) (string, error) {
		if _, err := w.must(ctx, `echo kept > /work/kept`); err != nil {
			return "", err
		}
		w.Disconnect()
		start := time.Now()
		if err := w.Tool.Stop(ctx, w.Name); err != nil {
			return "", err
		}
		slept := time.Since(start)
		start = time.Now()
		if err := w.Tool.Start(ctx, w.Name); err != nil {
			return "", err
		}
		if err := w.Connect(ctx); err != nil {
			return "", err
		}
		out, err := w.must(ctx, `cat /work/kept; curl -s -o /dev/null -w "%{http_code}" https://registry.npmjs.org/left-pad`)
		if err == nil && !strings.Contains(out, "kept") {
			err = fail("the file is gone: %s", out)
		}
		return fmt.Sprintf("asleep in %s, back in %s", slept.Round(10*time.Millisecond), time.Since(start).Round(10*time.Millisecond)), err
	}},
}

// Many opens several sandboxes at once.
func Many(ctx context.Context, t box.Tool, prefix string, spec box.Spec, n int) (string, error) {
	var group sync.WaitGroup
	problems := make([]error, n)
	start := time.Now()
	for i := range n {
		group.Go(func() {
			s, err := session.Open(ctx, t, fmt.Sprintf("%s-many-%d", prefix, i), spec, session.Way{Rules: permission.Packages(nil), Log: io.Discard})
			if err != nil {
				problems[i] = err
				return
			}
			defer s.Remove()
			out, code, err := s.Sh(ctx, fmt.Sprintf(`echo %d > /work/me; mkdir -p /work/n && cd /work/n && npm init -y >/dev/null && npm install --no-audit --no-fund express@4 >/dev/null 2>&1; cat /work/me; ls node_modules | wc -l`, i))
			if err != nil || code != 0 || !strings.HasPrefix(out, fmt.Sprint(i)) {
				problems[i] = fail("%d: %v %s", code, err, short(out))
			}
		})
	}
	group.Wait()
	for _, err := range problems {
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%d at once, each with an install, in %s", n, time.Since(start).Round(100*time.Millisecond)), nil
}

// Measure is how long an empty sandbox takes.
func Measure(ctx context.Context, t box.Tool, name string, spec box.Spec) (string, error) {
	start := time.Now()
	if err := box.Create(ctx, t, name, spec); err != nil {
		return "", err
	}
	out, code, err := box.Run(ctx, t, name, nil, nil, "true")
	made := time.Since(start)
	if err != nil || code != 0 {
		t.Remove(ctx, name)
		return "", fail("%d %v %s", code, err, short(out))
	}
	start = time.Now()
	if err := t.Remove(ctx, name); err != nil {
		return "", err
	}
	return fmt.Sprintf("usable after %s, gone after %s", made.Round(10*time.Millisecond), time.Since(start).Round(10*time.Millisecond)), nil
}

func lines(log []byte) (all []door.Entry) {
	for line := range bytes.Lines(log) {
		var e door.Entry
		if json.Unmarshal(line, &e) == nil {
			all = append(all, e)
		}
	}
	return all
}

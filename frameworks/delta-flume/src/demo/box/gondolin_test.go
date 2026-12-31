package box

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A stand-in for Gondolin's SDK, behind the real holder and the real gon: its
// machine is one text, "disk", which a checkpoint keeps. No machine starts.
const sdk = `
const fs = require("node:fs"), { Readable } = require("node:stream")
const knob = (name) => { try { return fs.readFileSync(__dirname + "/" + name, "utf8") } catch {} }
const wait = (ms) => new Promise((go) => setTimeout(go, Number(ms ?? 0)))
const make = async (disk) => {
  await wait(knob("boot"))
  return {
    start: async () => {}, close: () => knob("hang") ? new Promise(() => {}) : Promise.resolve(),
    checkpoint: async (to) => { fs.writeFileSync(to, "HALF"); await wait(knob("save")); fs.writeFileSync(to, disk) },
    exec: (args) => {
      args = args.slice(args.indexOf("--") + 1)
      if (args[0] === "write") disk += args[1]
      const out = args[0] === "read" ? disk : args[0] === "env" ? process.env[args[1]] ?? "" : ""
      return { stdout: Readable.from([Buffer.from(out + " ")]), stderr: Readable.from([]), result: Promise.resolve({ exitCode: 0 }) }
    },
  }
}
exports.VM = { create: () => make("") }
exports.VmCheckpoint = { load: async (from) => ({ resume: () => make(fs.readFileSync(from, "utf8")) }) }
`

func standIn(t *testing.T) gondolin {
	t.Helper()
	folder, err := os.MkdirTemp("/tmp", "box-") // a socket's path has to be short
	if err != nil {
		t.Fatal(err)
	}
	folder, _ = filepath.EvalSymlinks(folder)
	t.Cleanup(func() {
		exec.Command("pkill", "-9", "-f", folder+"/.*mjs").Run()
		os.RemoveAll(folder)
	})
	at := filepath.Join(folder, "sdk/node_modules/@earendil-works/gondolin")
	os.MkdirAll(at, 0o700)
	os.WriteFile(filepath.Join(at, "index.js"), []byte(sdk), 0o600)
	os.WriteFile(filepath.Join(at, "package.json"), []byte(`{"name":"@earendil-works/gondolin","main":"index.js"}`), 0o600)
	t.Setenv("GONDOLIN_SDK", filepath.Join(folder, "sdk"))
	gon := filepath.Join(folder, "gon")
	if out, err := exec.Command("go", "build", "-ldflags=-s -w", "-o", gon, "../cmd/gon").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return gondolin{gon, folder}
}

func holders(g gondolin) int {
	out, _ := exec.Command("pgrep", "-f", g.folder+"/.*mjs").Output()
	return len(strings.Fields(string(out)))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// turn sets something about the stand-in's next machines.
func turn(g gondolin, knob, to string) {
	os.WriteFile(filepath.Join(g.folder, "sdk/node_modules/@earendil-works/gondolin", knob), []byte(to), 0o600)
}

func disk(t *testing.T, g gondolin) string {
	t.Helper()
	out, code, err := Run(t.Context(), g, "a", nil, nil, "read")
	if err != nil || code != 0 {
		t.Fatal(code, err, out)
	}
	return out
}

func TestGondolinKeepsWork(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	Run(ctx, g, "a", nil, nil, "write", "ONE")
	must(t, g.Stop(ctx, "a"))
	if awake, _ := g.Awake(ctx); len(awake) > 0 || holders(g) > 0 {
		t.Fatal("still awake", awake, holders(g))
	}
	must(t, g.Start(ctx, "a"))
	Run(ctx, g, "a", nil, nil, "write", "TWO")
	// Saving takes longer than a run has left.
	turn(g, "save", "900")
	brief, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if g.Stop(brief, "a") == nil {
		t.Fatal("it was not slow")
	}
	must(t, g.Stop(ctx, "a")) // as the next run does
	must(t, g.Start(ctx, "a"))
	if got := disk(t, g); !strings.Contains(got, "ONETWO") {
		t.Fatalf("it has %q", got)
	}
	must(t, g.Remove(ctx, "a"))
	if left, _ := filepath.Glob(g.folder + "/a.*"); len(left) > 0 || holders(g) > 0 {
		t.Fatal("left behind:", left, holders(g))
	}
}

func TestGondolinAfterACrash(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	exec.Command("pkill", "-9", "-f", g.folder+"/.*mjs").Run()
	time.Sleep(200 * time.Millisecond)
	if awake, _ := g.Awake(ctx); len(awake) > 0 {
		t.Error("a dead one is awake")
	}
	turn(g, "boot", "500")
	must(t, g.Start(ctx, "a"))
	disk(t, g)
	must(t, g.Stop(ctx, "a"))
}

func TestGondolinMachineThatDoesNotClose(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	turn(g, "hang", "1")
	must(t, Create(ctx, g, "a", Spec{}))
	brief, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if all, _ := g.List(ctx); g.Remove(brief, "a") == nil || len(all) != 1 {
		t.Fatal("it is forgotten")
	}
	must(t, g.Remove(ctx, "a"))
	if holders(g) > 0 {
		t.Fatal("it is still there")
	}
}

func TestGondolinsHolderKnowsNoSecret(t *testing.T) {
	t.Setenv("BOXED_LOGIN", "decoy-login")
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	if out, _, _ := Run(ctx, g, "a", nil, nil, "env", "BOXED_LOGIN"); strings.Contains(out, "decoy") {
		t.Fatal(out)
	}
}

// Whoever removes a machine does not wait for its save.
func TestGondolinSaveThatHangs(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	Run(ctx, g, "a", nil, nil, "write", "ONE") // gon's own first start is slow
	turn(g, "save", "3600000")
	brief, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	g.Stop(brief, "a")
	long, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := g.Remove(long, "a"); err != nil || holders(g) > 0 {
		t.Fatalf("after 12 s: %v, %d holders", err, holders(g))
	}
}

// The run that starts a holder is killed before the machine has booted. The
// holder goes on, and the next start waits for it.
func TestGondolinHasOneHolder(t *testing.T) {
	if os.Getenv("TEST_START") != "" {
		gondolin{os.Getenv("TEST_GON"), os.Getenv("TEST_START")}.Start(t.Context(), "a")
		return
	}
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	Run(ctx, g, "a", nil, nil, "write", "ONE")
	must(t, g.Stop(ctx, "a"))
	turn(g, "boot", "1500")
	first := exec.Command(os.Args[0], "-test.run=^TestGondolinHasOneHolder$")
	first.Env = append(os.Environ(), "TEST_START="+g.folder, "TEST_GON="+g.program)
	must(t, first.Start())
	time.Sleep(700 * time.Millisecond)
	first.Process.Kill()
	first.Wait()
	turn(g, "boot", "0")
	g.Stop(ctx, "a") // as open does
	must(t, g.Start(ctx, "a"))
	Run(ctx, g, "a", nil, nil, "write", "TWO")
	time.Sleep(2 * time.Second) // the first one is ready now, too
	if n, got := holders(g), disk(t, g); n > 1 || !strings.Contains(got, "ONETWO") {
		t.Fatalf("%d holders, and the sandbox now has %q", n, got)
	}
}

// The computer shuts down: every program gets SIGTERM.
func TestGondolinKeepsWorkInAShutdown(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	Run(ctx, g, "a", nil, nil, "write", "ONE")
	exec.Command("pkill", "-TERM", "-f", g.folder+"/.*mjs").Run()
	for range 100 {
		if holders(g) == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(t, g.Start(ctx, "a"))
	if got := disk(t, g); !strings.Contains(got, "ONE") {
		t.Fatalf("it has %q", got)
	}
}

// The computer loses power while a machine saves.
func TestGondolinNeverKeepsHalfADisk(t *testing.T) {
	g, ctx := standIn(t), t.Context()
	must(t, Create(ctx, g, "a", Spec{}))
	Run(ctx, g, "a", nil, nil, "write", "ONE")
	must(t, g.Stop(ctx, "a"))
	must(t, g.Start(ctx, "a"))
	turn(g, "save", "60000")
	brief, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	g.Stop(brief, "a")
	exec.Command("pkill", "-9", "-f", g.folder+"/.*mjs").Run()
	for holders(g) > 0 {
		time.Sleep(20 * time.Millisecond)
	}
	must(t, g.Start(ctx, "a"))
	if got := disk(t, g); !strings.Contains(got, "ONE") {
		t.Fatalf("it has %q", got)
	}
}

func TestGondolinKeepsWorkInALastingFolder(t *testing.T) {
	if os.Getenv("GONDOLIN_HOME") != "" {
		t.Skip("someone has chosen another one")
	}
	home, _ := os.UserHomeDir()
	if folder := Tools["gondolin"].(gondolin).folder; !strings.HasPrefix(folder, home) || strings.HasPrefix(folder, os.TempDir()) {
		t.Fatal(folder)
	}
}

// Package install tests install.sh, which has no Go code of its own.
package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// releases is a place like GitHub, with one release for every system.
type releases struct {
	version string
	damaged bool
}

func (r *releases) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	archive := pack("#!/bin/sh\necho delta-flume " + r.version + "\n")
	switch base := filepath.Base(q.URL.Path); {
	case base == "latest" && r.version == "": // GitHub shows the empty list
		http.Redirect(w, q, "/releases", http.StatusFound)
	case base == "latest":
		http.Redirect(w, q, "/releases/tag/v"+r.version, http.StatusFound)
	case base == "checksums.txt":
		for _, build := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
			fmt.Fprintf(w, "%x  delta-flume-%s.tar.gz\n", sha256.Sum256(archive), build)
		}
	case strings.HasSuffix(base, ".tar.gz") && r.damaged:
		w.Write(archive[:len(archive)-9])
	case strings.HasSuffix(base, ".tar.gz"):
		w.Write(archive)
	}
}

func pack(program string) []byte {
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	files := tar.NewWriter(zip)
	files.WriteHeader(&tar.Header{Name: "delta-flume", Mode: 0o755, Size: int64(len(program))})
	files.Write([]byte(program))
	files.Close()
	zip.Close()
	return out.Bytes()
}

// computer is a new one, with an empty home folder.
type computer struct {
	*testing.T
	home, path, shell, from string
}

func (c *computer) install() (string, error) {
	cmd := exec.Command("/bin/sh", "../../install.sh")
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + c.path, "SHELL=" + c.shell, "DELTA_FLUME_RELEASES=" + c.from + "/releases"}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c *computer) must(says ...string) string {
	c.Helper()
	out, err := c.install()
	if err != nil {
		c.Fatalf("%v: %s", err, out)
	}
	for _, want := range says {
		if !strings.Contains(out, want) {
			c.Errorf("it does not say %q: %s", want, out)
		}
	}
	return out
}

func newComputer(t *testing.T, r *releases) *computer {
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	// A space in the path finds what is not quoted.
	return &computer{t, filepath.Join(t.TempDir(), "my home"), "/usr/bin:/bin:/usr/sbin:/sbin", "/bin/zsh", server.URL}
}

func TestInstallAndUpdate(t *testing.T) {
	r := &releases{version: "0.1.7"}
	c := newComputer(t, r)
	c.must("Installed delta-flume 0.1.7", ".zshrc", "Open a new terminal", "delta-flume connect --server")
	for _, name := range []string{"delta-flume", "delta", "flume", "dfl"} {
		if out, err := exec.Command(filepath.Join(c.home, ".local/bin", name)).Output(); err != nil || string(out) != "delta-flume 0.1.7\n" {
			t.Errorf("%s: %q, %v", name, out, err)
		}
	}
	rc, _ := os.ReadFile(filepath.Join(c.home, ".zshrc"))

	r.version = "0.1.8"
	if out := c.must("Installed delta-flume 0.1.8", "restart it"); strings.Contains(out, "another program") {
		t.Errorf("an update takes its own short names for someone else's: %s", out)
	}
	if again, _ := os.ReadFile(filepath.Join(c.home, ".zshrc")); !bytes.Equal(rc, again) {
		t.Errorf(".zshrc changed again: %s", again)
	}
	c.path = filepath.Join(c.home, ".local/bin") + ":" + c.path
	if out := c.must(); strings.Contains(out, "new terminal") {
		t.Errorf("the terminal finds it already: %s", out)
	}
	if left, _ := filepath.Glob(filepath.Join(c.home, ".local/bin", ".delta*")); len(left) > 0 {
		t.Errorf("it leaves %v behind", left)
	}
}

// TestNewTerminalsFindIt: what this terminal finds, and what is only in a
// comment, says nothing about the next one.
func TestNewTerminalsFindIt(t *testing.T) {
	for name, set := range map[string]func(c *computer){
		"an empty home":              func(*computer) {},
		"this terminal has the path": func(c *computer) { c.path = filepath.Join(c.home, ".local/bin") + ":" + c.path },
		"the line is a comment": func(c *computer) {
			os.WriteFile(filepath.Join(c.home, ".zshrc"), []byte("# export PATH=\"$HOME/.local/bin:$PATH\""), 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer(t, &releases{version: "0.1.7"})
			os.MkdirAll(c.home, 0o755)
			set(c)
			c.must()
			c.must() // twice adds the line once
			text, _ := os.ReadFile(filepath.Join(c.home, ".zshrc"))
			if got := strings.Count("\n"+string(text), "\nexport PATH="); got != 1 {
				t.Errorf("the line is there %d times: %s", got, text)
			}
			next := exec.Command("/bin/sh", "-c", `. "$HOME/.zshrc"; delta-flume version`)
			next.Env = []string{"HOME=" + c.home, "PATH=/usr/bin:/bin"}
			if out, err := next.CombinedOutput(); err != nil || string(out) != "delta-flume 0.1.7\n" {
				t.Errorf("a new terminal: %q, %v", out, err)
			}
		})
	}
}

func TestInstallLeavesOtherProgramsAlone(t *testing.T) {
	c := newComputer(t, &releases{version: "0.1.7"})
	bin, tools := filepath.Join(c.home, ".local/bin"), t.TempDir()
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "flume"), []byte("mine"), 0o755)
	os.WriteFile(filepath.Join(tools, "delta"), []byte("a viewer for diffs"), 0o755)
	c.path += ":" + tools
	c.must("delta is another program here ("+tools, "flume is another program here ("+bin)
	if text, _ := os.ReadFile(filepath.Join(bin, "flume")); string(text) != "mine" {
		t.Errorf("it replaced another program: %q", text)
	}
	if _, err := os.Lstat(filepath.Join(bin, "delta")); err == nil {
		t.Error("it hides another program")
	}
}

func TestInstallNothingWhenSomethingIsWrong(t *testing.T) {
	r := &releases{version: "0.1.7", damaged: true}
	c := newComputer(t, r)
	for _, tc := range []struct {
		says string
		set  func()
	}{
		{"the download is damaged", func() {}},
		{"there is no release", func() { r.version = "" }},
		{"cannot reach", func() { c.from = "http://127.0.0.1:1" }},
	} {
		tc.set()
		if out, err := c.install(); err == nil || !strings.Contains(out, "was not installed: ") || !strings.Contains(out, tc.says) {
			t.Errorf("got %v and %q, want %q", err, out, tc.says)
		}
	}
	if _, err := os.Stat(c.home); err == nil {
		t.Error("it left something behind")
	}
}

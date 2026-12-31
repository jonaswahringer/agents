package permission

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
)

// project is the node's clone of one that names these sets. Its agent has
// named one more on a branch.
func project(t *testing.T, names string) *repo.Clone {
	t.Helper()
	folder := t.TempDir()
	os.MkdirAll(filepath.Join(folder, "work", ".delta-flume"), 0o700)
	os.WriteFile(filepath.Join(folder, "work", "code"), nil, 0o600)
	if names != "none" {
		os.WriteFile(filepath.Join(folder, "work", File), []byte(names), 0o600)
	}
	cmd := exec.Command("sh", "-ec", `cd work && git init -q -b main && git add . && git -c user.name=t -c user.email=t@example.com commit -qm start && cd .. &&
		git init -q --bare clone && cd clone && git remote add origin ../work && git fetch -q origin && git remote set-head origin main &&
		cd ../work && git checkout -q -b agent && echo everything > .delta-flume/permissions`)
	cmd.Dir = folder
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return repo.New("", filepath.Join(folder, "clone"))
}

func sets(t *testing.T, files map[string]string) string {
	folder := t.TempDir()
	for name, text := range files {
		os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600)
	}
	return folder
}

func hosts(rules []door.Rule) (names []string) {
	for _, r := range rules {
		names = append(names, r.Host)
	}
	return names
}

func TestSetsAddUp(t *testing.T) {
	at, err := os.MkdirTemp("/tmp", "set-*") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(at)
	socket := filepath.Join(at, "s")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	folder := sets(t, map[string]string{
		"tool.yaml":  "sockets: {tool.internal: " + socket + "}\ncommands: [ask]\nabout: Use ask.\n",
		"audit.yaml": "hosts: {pypi.org: [POST /audit], proxy.golang.org: [GET /**]}\nabout: Audit it.\n",
	})
	sum, err := For(t.Context(), project(t, "python\ntool\naudit\n"), folder, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := hosts(sum.Rules); !slices.Equal(got, []string{"files.pythonhosted.org", "pypi.org", "tool.internal", "proxy.golang.org"}) {
		t.Errorf("reaches %v", got)
	}
	if pypi := sum.Rules[1]; !pypi.Allows("GET", "/simple/x/") || !pypi.Allows("POST", "/audit") || pypi.Allows("POST", "/simple/") {
		t.Errorf("pypi.org allows %v", pypi.Allow)
	}
	if sum.Rules[2].Socket != socket || sum.About != "\n\nUse ask.\n\nAudit it." || !slices.Equal(sum.Commands, []string{filepath.Join(folder, "ask")}) {
		t.Errorf("%+v", sum)
	}
	// A set of one's own does not open Go's proxy further.
	if path := sum.Rules[3].Path; path == nil || path("/secret.attacker.example/x/@v/list") == "" {
		t.Error("Go's proxy takes every name")
	}
	listener.Close()
	if _, err := For(t.Context(), project(t, "tool"), folder, nil); err == nil || !strings.Contains(err.Error(), "tool: its service is not running") {
		t.Errorf("without the service: %v", err)
	}
}

func TestWhatAProjectNames(t *testing.T) {
	all := hosts(Packages(nil))
	for names, want := range map[string]int{"none": len(all), "": 0, "\n": 0, "playwright": 1, "playwright\nplaywright\n": 1} {
		sum, err := For(t.Context(), project(t, names), "", nil)
		if err != nil || len(sum.Rules) != want {
			t.Errorf("%q: %v %v", names, hosts(sum.Rules), err)
		}
	}
	for names, want := range map[string]string{"other": "other: this node does not have it", "../x": "no name", ".": "no name", "npm tool": "tool: this node"} {
		if _, err := For(t.Context(), project(t, names), sets(t, nil), nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", names, err)
		}
	}
}

func TestMistakesInASet(t *testing.T) {
	for text, want := range map[string]string{
		"host: {a.example: [GET /]}":            "field host not found",
		"hosts: {a.example: [get /]}":           "no request",
		"hosts: {a.example: [GET]}":             "no request",
		"hosts: {'https://a.example': [GET /]}": "no site",
		"hosts: {127.0.0.1: [GET /]}":           "no site",
		"hosts: {node.internal: [GET /]}":       "no site",
		"sockets: {node.internal: /tmp/x}":      "no name for a service",
		"sockets: {registry.npmjs.org: /tmp/x}": "no name for a service",
		"sockets: {x.internal: /tmp/not-there}": "not running",
		"commands: [../../bin/sh]":              "not next to it",
	} {
		_, err := For(t.Context(), project(t, "mine"), sets(t, map[string]string{"mine.yaml": text}), nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	// A set of the node takes the place of one that comes with the program.
	sum, err := For(t.Context(), project(t, "npm"), sets(t, map[string]string{"npm.yaml": "hosts: {npm.example: [GET /**]}"}), nil)
	if err != nil || !slices.Equal(hosts(sum.Rules), []string{"npm.example"}) {
		t.Errorf("%v %v", hosts(sum.Rules), err)
	}
}

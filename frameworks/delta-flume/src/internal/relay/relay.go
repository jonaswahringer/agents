// Package relay passes package downloads on to agents in a sandbox.
//
// Some package managers cannot download anything in the sandbox of macOS
// themselves: they ask a system service whether they can trust a server, and
// the sandbox keeps them from it. Go also needs a host that anyone can store
// files on, which an agent must not reach.
package relay

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

// The paths under which a registry is reachable.
const (
	Go        = "/go/"
	PyPI      = "/pypi/"
	pypiFiles = "/pypi-files/"
	// checksums is where Go looks for its signed log of what every module
	// holds, when a module proxy says that it has it.
	checksums = Go + "sumdb/sum.golang.org/"
)

const pypiFilesHost = "https://files.pythonhosted.org/"

// Relay answers GET requests with what a registry has at the same path. It
// needs no login, because it has only what everyone can download.
type Relay struct {
	http http.Client
	// from maps each path to its registry.
	from map[string]string
}

// New returns a relay to the public registries.
func New() *Relay {
	return &Relay{from: map[string]string{
		Go:        "https://proxy.golang.org/",
		checksums: "https://sum.golang.org/",
		PyPI:      "https://pypi.org/",
		pypiFiles: pypiFilesHost,
	}}
}

// prefix is the longest path of the relay that a path starts with.
func (rl *Relay) prefix(path string) (longest string) {
	for prefix := range rl.from {
		if strings.HasPrefix(path, prefix) && len(prefix) > len(longest) {
			longest = prefix
		}
	}
	return longest
}

// Paths are the ones the relay answers.
func (*Relay) Paths() []string { return []string{Go, PyPI, pypiFiles} }

func (rl *Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	if path == checksums+"supported" {
		return // with 200, which says yes
	}
	prefix := rl.prefix(path)
	if prefix == "" || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	ask, err := http.NewRequestWithContext(r.Context(), r.Method, rl.from[prefix]+strings.TrimPrefix(path, prefix), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Go's registry would fetch a module it does not have yet from the address
	// in the module's name. An agent could write what it knows into that name,
	// and whoever owns the address would read it. This header, which the
	// registry and its log both know, keeps them to what they already have.
	if strings.HasPrefix(prefix, Go) {
		ask.Header.Set("Disable-Module-Fetch", "true")
	}
	// PyPI answers in the format that is asked for, and pip resumes downloads.
	for _, name := range []string{"Accept", "Range"} {
		if value := r.Header.Get(name); value != "" {
			ask.Header.Set(name, value)
		}
	}
	answer, err := rl.http.Do(ask)
	if err != nil {
		http.Error(w, "the registry does not answer: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer answer.Body.Close()
	header := w.Header()
	for _, name := range []string{"Content-Type", "Content-Range", "ETag", "Last-Modified"} {
		if value := answer.Header.Get(name); value != "" {
			header.Set(name, value)
		}
	}
	if prefix != PyPI {
		w.WriteHeader(answer.StatusCode)
		io.Copy(w, answer.Body)
		return
	}
	// Its pages name the files with their full address. The path alone will do,
	// and leaves it to the caller how it reaches the relay.
	page, err := io.ReadAll(io.LimitReader(answer.Body, maxPage))
	if err != nil {
		http.Error(w, "the registry stopped answering: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.WriteHeader(answer.StatusCode)
	w.Write(bytes.ReplaceAll(page, []byte(pypiFilesHost), []byte(pypiFiles)))
}

// maxPage is far more than the largest page of PyPI.
const maxPage = 128 << 20

package permission

import (
	"bufio"
	"bytes"
	"regexp"
	"strings"
	"unicode"

	"github.com/jonaswahringer/delta-flume/src/demo/door"
)

// golang looks closer at what is asked of Go's proxy, whatever set allows it.
// The proxy asks the host that a module's name starts with, so a made-up name
// would carry text to any site. Allowed is what the project has in its go.sum,
// and more from the large hosts. sums must not come from an agent.
func golang(rules []door.Rule, sums []byte) []door.Rule {
	m := modules{}
	for line := bufio.NewScanner(bytes.NewReader(sums)); line.Scan(); {
		if name, _, ok := strings.Cut(line.Text(), " "); ok {
			m[escape(name)] = true
		}
	}
	for i := range rules {
		if host := rules[i].Host; host == "proxy.golang.org" || host == "sum.golang.org" {
			rules[i].Path = m.refuse
		}
	}
	return rules
}

// modules are those that a project has, as Go's proxy writes them.
type modules map[string]bool

// large hosts tell nobody else which modules they are asked for.
var large = regexp.MustCompile(`^(github\.com|golang\.org|google\.golang\.org|gopkg\.in|go\.uber\.org|rsc\.io|k8s\.io|sigs\.k8s\.io|go\.opentelemetry\.io|cloud\.google\.com)/`)

var (
	version = regexp.MustCompile(`^v[0-9]{1,10}\.[0-9]{1,10}\.[0-9]{1,10}[0-9A-Za-z.!+-]{0,80}$`)
	file    = regexp.MustCompile(`^(latest|v/list|v/v[0-9]{1,10}\.[0-9]{1,10}\.[0-9]{1,10}[0-9A-Za-z.!+-]{0,80}\.(info|mod|zip))$`)
	// Go gives a pseudo-version that follows no tag the major version of the
	// module, but takes any other for a repository without a go.mod.
	untagged = regexp.MustCompile(`^v([1-9][0-9]*)\.0\.0-[0-9]{14}-`)
	log      = regexp.MustCompile(`^/(latest|supported|tile/.*)$`)
)

// refuse reads what is asked of the proxy or of the checksums, which the proxy
// passes on.
func (m modules) refuse(path string) (why string) {
	path, _ = strings.CutPrefix(path, "/sumdb/sum.golang.org")
	if log.MatchString(path) {
		return ""
	}
	name, asked, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/@")
	ok = ok && file.MatchString(asked)
	if lookup, is := strings.CutPrefix(path, "/lookup/"); is {
		name, asked, ok = strings.Cut(lookup, "@")
		ok = ok && version.MatchString(asked)
	}
	number := untagged.FindStringSubmatch(strings.TrimPrefix(asked, "v/"))
	switch {
	case number != nil && !strings.HasSuffix(name, "/v"+number[1]) && !strings.HasSuffix(name, ".v"+number[1]):
		return "this major version is not the module's, and Go's proxy would publish it"
	case !ok:
		return "this is not a version of a Go module"
	case m[name]:
		return ""
	case !large.MatchString(name):
		return "this Go module is not in the project's go.sum, and its host is not a known one"
	case strings.ContainsRune(name, '!') || name != strings.ToLower(name):
		// GitHub takes every spelling of a name, and Go's proxy publishes
		// each as a new module. So the capitals could spell a text.
		return "a Go module with capital letters must be in the project's go.sum already"
	}
	return ""
}

// escape writes capital letters as Go's proxy wants them.
func escape(module string) string {
	var b strings.Builder
	for _, r := range module {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

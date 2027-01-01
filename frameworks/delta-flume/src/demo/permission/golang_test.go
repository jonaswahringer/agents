package permission

import (
	"strings"
	"testing"
)

const sums = `modernc.org/sqlite v1.53.0 h1:x=
github.com/BurntSushi/toml v1.6.0 h1:x=
code.example/Big/mod v1.0.0/go.mod h1:x=
`

func TestWhatAnAgentCanReadFromTheRegistries(t *testing.T) {
	allowed := func(host, line string) bool {
		for _, rule := range Packages([]byte(sums)) {
			if rule.Host == host {
				method, path, _ := strings.Cut(line, " ")
				return rule.Allows(method, path) && (rule.Path == nil || rule.Path(path) == "")
			}
		}
		return false
	}
	for line, want := range map[string]bool{
		"registry.npmjs.org GET /left-pad":                                 true,
		"registry.npmjs.org PUT /left-pad":                                 false,
		"registry.npmjs.org POST /-/npm/v1/security/advisories/bulk":       true,
		"registry.npmjs.org POST /-/v1/login":                              false,
		"pypi.org POST /simple/":                                           false,
		"proxy.golang.org GET /github.com/!burnt!sushi/toml/@v/v1.6.0.zip": true,
		"proxy.golang.org GET /modernc.org/sqlite/@v/list":                 true,
		"proxy.golang.org GET /code.example/!big/mod/@v/v1.0.0.mod":        true,
		"proxy.golang.org GET /secret.attacker.example/x/@v/list":          false,
		"proxy.golang.org GET /modernc.org.attacker.example/x/@v/list":     false,
		// The host would hear what is below a module of its own.
		"proxy.golang.org GET /code.example/!big/mod/some-text/@v/list": false,
		"proxy.golang.org GET /code.example/!big/mod/@v/some-text.info": false,
		// Every spelling would be published as a new module.
		"proxy.golang.org GET /github.com/!some/te!xt/@v/list":                          false,
		"proxy.golang.org GET /github.com/Some/text/@v/list":                            false,
		"proxy.golang.org GET /github.com/some/text/@latest":                            true,
		"proxy.golang.org GET /golang.org/toolchain/@v/v0.0.1-go1.26.4.linux-arm64.zip": true,
		"proxy.golang.org GET /sumdb/sum.golang.org/supported":                          true,
		"sum.golang.org GET /lookup/github.com/!some/text@v1.0.0":                       false,
		// Go takes any major version for a repository without a go.mod.
		"proxy.golang.org GET /github.com/some/text/@v/v1234567.0.0-20261225193112-7743bfcf8d97+incompatible.info": false,
		"sum.golang.org GET /lookup/github.com/some/text@v1234567.0.0-20261225193112-7743bfcf8d97+incompatible":    false,
		"proxy.golang.org GET /github.com/some/text/@v/v0.0.0-20261225193112-7743bfcf8d97.info":                    true,
		"proxy.golang.org GET /github.com/some/text/v3/@v/v3.0.0-20261225193112-7743bfcf8d97.info":                 true,
		"proxy.golang.org GET /gopkg.in/yaml.v3/@v/v3.0.0-20261225193112-7743bfcf8d97.mod":                         true,
		"proxy.golang.org GET /github.com/some/text/@v/v1.12345678901234567890.0.info":                             false,
		"proxy.golang.org GET /code.example/other/@v/list":                                                         false,
		"sum.golang.org GET /lookup/modernc.org/sqlite@v1.53.0":                                                    true,
		"sum.golang.org GET /lookup/secret.attacker.example/x@v1.0.0":                                              false,
		"proxy.golang.org GET /sumdb/sum.golang.org/lookup/secret.attacker.example/x@v1":                           false,
		"proxy.golang.org GET /sumdb/sum.golang.org/tile/8/0/001":                                                  true,
		"storage.googleapis.com GET /proxy-golang-org-prod/a":                                                      true,
		"storage.googleapis.com GET /someones-bucket/a":                                                            false,
		"storage.googleapis.com PUT /proxy-golang-org-prod/a":                                                      false,
		"example.com GET /": false,
	} {
		host, rest, _ := strings.Cut(line, " ")
		if got := allowed(host, rest); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}

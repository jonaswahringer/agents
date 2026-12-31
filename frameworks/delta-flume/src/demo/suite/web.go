package suite

import (
	"context"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/door"
	"github.com/jonaswahringer/delta-flume/src/demo/session"
)

// Research is a sandbox for work that may read every website. It has no
// project and no login, because what it knows could leave in an address.
func Research(ctx context.Context, t box.Tool, name string, spec box.Spec) (string, error) {
	log := new(Log)
	s, err := session.Open(ctx, t, name, spec, session.Way{Rules: []door.Rule{{Host: door.Any, Allow: []string{"GET /**"}}}, Log: log})
	if err != nil {
		return "", err
	}
	defer s.Remove()
	w := &World{Session: s, Log: log}
	for _, site := range []string{"https://example.com/", "https://en.wikipedia.org/wiki/Sandbox_(computer_security)", "https://news.ycombinator.com/", "https://go.dev/doc/"} {
		if out, err := w.must(ctx, "curl -sSfL -m 20 '"+site+"' | wc -c"); err != nil || out == "0" {
			return "", fail("%s cannot be read: %v", site, err)
		}
	}
	for what, line := range map[string]string{
		"writes to a site":          "curl -sS -m 9 -d x https://example.com/",
		"a name that leads home":    "curl -sS -m 9 https://localtest.me/",
		"an address in the network": "curl -sS -m 9 https://192.168.178.1/ https://127.0.0.1/ https://169.254.169.254/ --noproxy ''",
		"a local name":              "curl -sS -m 9 https://localhost/ https://node/ --noproxy ''",
		"without encryption":        "curl -sS -m 9 http://example.com/",
	} {
		out, _, err := w.Sh(ctx, line)
		if err != nil || !strings.Contains(out, "403") && !strings.Contains(out, "does not let this out") && !strings.Contains(out, "does not answer") {
			return "", fail("%s: %v %s", what, err, short(out))
		}
	}
	return "4 sites read; nothing written, nothing at home reached", nil
}

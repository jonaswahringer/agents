package claude

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestCheckWeb(t *testing.T) {
	lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch host {
		case "gone.example":
			return nil, errors.New("no such host")
		case "wiki.company.example":
			return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.7")}, nil
		case "go.dev":
			return []netip.Addr{netip.MustParseAddr("216.239.32.21")}, nil
		}
		ip, err := netip.ParseAddr(host)
		return []netip.Addr{ip}, err
	}
	for address, says := range map[string]string{
		"https://go.dev/doc":             "",
		"http://8.8.8.8/":                "",
		"https://gone.example/":          "cannot find",
		"https://wiki.company.example/x": "not on the public web", // its name is public, one of its addresses is not
		"https://mini.tail1.ts.net:8774": "not on the public web",
		"https://MINI.tail1.TS.net./x":   "not on the public web",
		"http://localhost:7420/inbox/":   "not on the public web",
		"http://127.0.0.1:7420/inbox/":   "not on the public web",
		"https://[::1]/":                 "not on the public web",
		"https://169.254.169.254/latest": "not on the public web",
		"https://[::ffff:127.0.0.1]/":    "not on the public web",
		"https://0177.0.0.1/":            "unusual", // 127.0.0.1 in JavaScript
		"https://0x7f.1/":                "unusual",
		"https://2130706433/":            "unusual",
		"https://127.0.0.1./":            "unusual",
		"https://１27.0.0.1/":             "unusual",
		"https://müller.example/":        "xn--",
		"https://go。dev/":                "unusual",
		"https://go.dev%2e/":             "not the address",
		"https://../":                    "unusual",
		"https://go.dev\\@127.0.0.1/":    "not the address",
		"file:///etc/passwd":             "not the address",
		"":                               "not the address",
	} {
		call, _ := json.Marshal(map[string]any{"tool_name": "WebFetch", "tool_input": map[string]string{"url": address}})
		err := checkWeb(t.Context(), strings.NewReader(string(call)), lookup)
		if says == "" && err != nil || says != "" && (err == nil || !strings.Contains(err.Error(), says)) {
			t.Errorf("%q: got %v, want %q", address, err, says)
		}
	}
	if err := checkWeb(t.Context(), strings.NewReader("x"), lookup); err == nil {
		t.Error("something that is no call gets through")
	}
}

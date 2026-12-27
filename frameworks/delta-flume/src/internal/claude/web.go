package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/network"
)

// Claude Code reads web pages itself, outside the sandbox that its shell runs
// in. So a page could make an agent open the pages of your own network, and
// carry off what they say in the next address. Claude Code asks this program
// before each page, and it lets only public ones through. A page that sends
// the agent on to another host is asked about again.
//
// A name can lead somewhere else once it was checked. That gains nothing,
// because Claude Code reads every page over https, also when its address says
// http: a machine of yours has no certificate for a stranger's name.

// WebCheck is the command that Claude Code runs before it reads a page.
const WebCheck = "check-web"

// webCheck is WebCheck for a shell. Claude Code takes only exit code 2 for a
// no, so every other failure has to become one.
func webCheck() (string, error) {
	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	return "'" + strings.ReplaceAll(program, "'", `'\''`) + "' " + WebCheck + " || exit 2", nil
}

// CheckWeb reads what Claude Code is about to do, and returns nil when it may.
func CheckWeb(ctx context.Context, asked io.Reader) error {
	return checkWeb(ctx, asked, net.DefaultResolver.LookupNetIP)
}

// odd finds a host that Claude Code can take for another one than this program
// does. JavaScript reads 0177.0.0.1 and 0x7f.1 as 127.0.0.1, and turns letters
// such as a wide 1 into plain ones first.
func odd(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	if strings.ContainsFunc(host, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '.' || r == '-' || r == '_')
	}) {
		return true
	}
	host = strings.TrimSuffix(host, ".")
	last := host[strings.LastIndex(host, ".")+1:]
	return last == "" || '0' <= last[0] && last[0] <= '9' // no domain on the internet ends in a number
}

func checkWeb(ctx context.Context, asked io.Reader, lookup func(ctx context.Context, network, host string) ([]netip.Addr, error)) error {
	var call struct {
		Input struct {
			URL string `json:"url"`
		} `json:"tool_input"`
	}
	if err := json.NewDecoder(asked).Decode(&call); err != nil {
		return err
	}
	u, err := url.Parse(call.Input.URL)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("that is not the address of a web page")
	}
	if odd(u.Hostname()) {
		return fmt.Errorf("%q is an unusual way to write an address. Write numbers as in 192.0.2.1, and a name with other letters than a to z in its xn-- form", u.Hostname())
	}
	no := fmt.Errorf("%s is not on the public web, and you can read only pages that are", u.Hostname())
	if network.PrivateHost(u.Hostname()) {
		return no
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addresses, err := lookup(ctx, "ip", u.Hostname())
	if err != nil {
		return fmt.Errorf("cannot find %s", u.Hostname())
	}
	for _, ip := range addresses {
		if !network.Public(ip) {
			return no
		}
	}
	return nil
}

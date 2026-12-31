package door

import (
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

func TestEveryWebsiteIsNoWayHome(t *testing.T) {
	d := New(nil, []Rule{{Host: Any, Allow: []string{"GET /**"}}, {Host: "special.example", Allow: []string{"GET /one"}}}, nil, nil)
	for host, want := range map[string]bool{
		"example.com": true, "EXAMPLE.com": true, "a.b.example.co.uk": true, "xn--bcher-kva.example": true,
		"localhost": false, "minj": false, "127.0.0.1": false, "[::1]": false, "::1": false, "2130706433": false, "0x7f.1": false, "127.1": false,
		"example.com.": false, "a..b": false, "*": false, "": false, "a b.com": false, "x@example.com": false, "example.com/path": false, "example.com:443": false,
	} {
		if _, got := d.rule(host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
	// A host with a rule of its own does not get the wide one.
	if rule, _ := d.rule("special.example"); rule.Allows(http.MethodGet, "/two") || !rule.Allows(http.MethodGet, "/one") {
		t.Error("the wide rule was used")
	}
	if rule, _ := d.rule("example.com"); rule.Host != "example.com" || rule.Allows(http.MethodPost, "/") {
		t.Error(rule)
	}
}

// With every website the sandbox picks the name, and whoever owns the name picks
// the address.
func TestThisMachinesOwnNetworks(t *testing.T) {
	_, home, _ := net.ParseCIDR("2001:db8:1:2::/64")
	own := []net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8:1:2::5"), Mask: home.Mask}, &net.IPNet{IP: net.IPv4(203, 0, 113, 7).To4(), Mask: net.CIDRMask(24, 32)}}
	for address, want := range map[string]bool{"2001:db8:1:2::9": true, "2001:db8:1:3::9": false, "203.0.113.9": true, "203.0.114.9": false} {
		if got := near(netip.MustParseAddr(address), own); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
}

func TestACertificateForEveryName(t *testing.T) {
	ca, err := NewAuthority()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"a.example", "b.example"} {
		cert, err := ca.For(host)
		if err != nil {
			t.Fatal(err)
		}
		leaf, _ := x509.ParseCertificate(cert.Certificate[0])
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(ca.PEM)
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots}); err != nil {
			t.Error(err)
		}
	}
}

func TestThisMachineIsNotDialled(t *testing.T) {
	own, _ := net.InterfaceAddrs()
	for _, one := range own {
		address, _ := netip.AddrFromSlice(one.(*net.IPNet).IP)
		if !isPublic(address.Unmap()) {
			continue
		}
		if _, err := public(t.Context(), "tcp", net.JoinHostPort(address.String(), "443")); err == nil || !strings.Contains(err.Error(), "no public address") {
			t.Fatal(err)
		}
		return
	}
	t.Skip("this machine has no address that looks public")
}

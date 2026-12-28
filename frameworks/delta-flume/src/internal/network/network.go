// Package network tells the user's private network from the internet.
package network

import (
	"net/netip"
	"strings"
)

// tailscale is the range that Tailscale gives its machines. It is shared
// address space, which no router on the internet passes on.
var tailscale = netip.MustParsePrefix("100.64.0.0/10")

// Private reports whether the internet cannot reach an address.
func Private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || tailscale.Contains(ip)
}

// Public reports whether an address is one on the internet. Some are neither
// private nor public, such as the ones that a machine gives itself.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !Private(ip)
}

// Loopback reports whether a host is this machine, for itself only.
func Loopback(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback() || strings.EqualFold(host, "localhost")
}

// PrivateHost reports whether nobody on the internet can have a host's name or
// address.
func PrivateHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return Private(ip)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !strings.Contains(host, ".") {
		return true // such as localhost
	}
	for _, end := range []string{".ts.net", ".local", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

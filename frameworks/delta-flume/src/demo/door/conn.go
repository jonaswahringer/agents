package door

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// public dials only addresses of the public internet, whatever a name says.
func public(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	own, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	err = fmt.Errorf("%s has no public address", host)
	for _, addr := range addrs {
		if !isPublic(addr.Unmap()) || near(addr.Unmap(), own) {
			continue
		}
		var conn net.Conn
		if conn, err = dialer.DialContext(ctx, network, net.JoinHostPort(addr.Unmap().String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, err
}

var (
	// global is what the public internet uses of IPv6.
	global = netip.MustParsePrefix("2000::/3")
	// special are parts of the public ranges that lead elsewhere.
	special = prefixes("0.0.0.0/8", "100.64.0.0/10" /* Tailscale */, "192.0.0.0/24", "192.88.99.0/24", "198.18.0.0/15", "240.0.0.0/4", "2001::/23", "2002::/16")
)

func prefixes(all ...string) (parsed []netip.Prefix) {
	for _, text := range all {
		parsed = append(parsed, netip.MustParsePrefix(text))
	}
	return parsed
}

// near: it is in one of this machine's own networks. With IPv6, the machines at
// home have addresses that look public.
func near(a netip.Addr, own []net.Addr) bool {
	return slices.ContainsFunc(own, func(one net.Addr) bool {
		network, ok := one.(*net.IPNet)
		return ok && network.Contains(a.AsSlice())
	})
}

func isPublic(a netip.Addr) bool {
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.Is6() && !global.Contains(a) {
		return false
	}
	for _, p := range special {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// serve answers the requests on one connection. A handler that fails takes
// only its own connection down.
func serve(conn net.Conn, handler http.Handler) {
	server := &http.Server{
		Handler: handler, MaxHeaderBytes: maxHeader, ReadHeaderTimeout: 5 * time.Minute, ErrorLog: log.New(io.Discard, "", 0),
	}
	one := &single{conn: conn, done: make(chan struct{})}
	server.Serve(one)
}

// buffered reads what a reader has already taken from the connection first.
type buffered struct {
	net.Conn
	in *bufio.Reader
}

func (b *buffered) Read(p []byte) (int, error) { return b.in.Read(p) }

// single is a listener with one connection.
type single struct {
	conn net.Conn
	once sync.Once
	done chan struct{}
}

func (s *single) Accept() (conn net.Conn, err error) {
	s.once.Do(func() { conn = &closing{Conn: s.conn, closed: s.done} })
	if conn != nil {
		return conn, nil
	}
	<-s.done
	return nil, io.EOF
}
func (s *single) Close() error   { return nil }
func (s *single) Addr() net.Addr { return s.conn.LocalAddr() }

type closing struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

func (c *closing) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { close(c.closed) })
	return err
}

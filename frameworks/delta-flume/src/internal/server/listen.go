package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/network"
)

// Listen opens the address the API is on. It refuses an address that the
// internet could reach, because the line itself is not encrypted: that is the
// job of the private network, such as Tailscale.
func Listen(address string) (net.Listener, error) {
	at, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, fmt.Errorf("listen on %q: want an IP address and a port, such as 127.0.0.1:7420", address)
	}
	if !network.Private(at.Addr()) {
		return nil, fmt.Errorf("listen on %s: that is not an address in a private network", at.Addr())
	}
	return net.Listen("tcp", at.String())
}

// Serve answers requests until ctx ends, and then finishes the ones it has.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler, ReadTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// A trigger can wait for two fetches. See project.Find.
	last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 50*time.Second)
	defer cancel()
	return server.Shutdown(last)
}

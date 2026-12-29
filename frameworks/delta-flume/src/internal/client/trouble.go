package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"syscall"

	"github.com/jonaswahringer/delta-flume/src/internal/network"
)

// Refused is the error when the server answered no, and would again.
type Refused struct{ why string }

func (r *Refused) Error() string { return r.why }

// Unknown is the error when the server answered that it does not know the
// token. Someone may have removed it.
type Unknown struct{ why string }

func (u *Unknown) Error() string { return u.why }

// NotOurs is the error when something answers that does not know what was asked.
type NotOurs struct{ server string }

func (n *NotOurs) Error() string {
	return n.server + " is not a delta-flume server, or an older one than this program; is the address right, and the server up to date?"
}

const sameNetwork = "is this computer in the same private network? If you use Tailscale, is it on?"

// unreached says in plain words why a request got no answer.
func (c *Client) unreached(err error) error {
	var (
		name    *net.DNSError
		waited  net.Error
		request *url.Error
	)
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &name) && name.IsNotFound:
		return fmt.Errorf("cannot find %s; %s", c.server, sameNetwork)
	case errors.Is(err, syscall.ECONNREFUSED):
		return c.notRunning()
	case errors.As(err, &waited) && waited.Timeout(), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTDOWN):
		return fmt.Errorf("%s does not answer; is its computer on, and %s", c.server, sameNetwork)
	case errors.As(err, &request):
		return fmt.Errorf("cannot reach %s: %w", c.server, request.Err)
	}
	return fmt.Errorf("cannot reach %s: %w", c.server, err)
}

// strange says what an answer means that delta-flume did not write.
func (c *Client) strange(status int) error {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		// Something in front of the server answers, such as Tailscale.
		return c.notRunning()
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return c.notOurs()
	}
	return fmt.Errorf("%s answered %d %s; is that the address of delta-flume?", c.server, status, http.StatusText(status))
}

func (c *Client) notOurs() error { return &NotOurs{c.server} }

func (c *Client) notRunning() error {
	if u, err := url.Parse(c.server); err == nil && network.Loopback(u.Hostname()) {
		return fmt.Errorf("delta-flume is not running on %s; start it with: delta-flume serve", c.server)
	}
	return fmt.Errorf("the computer answers, but delta-flume is not running on %s; start it there with: delta-flume serve", c.server)
}

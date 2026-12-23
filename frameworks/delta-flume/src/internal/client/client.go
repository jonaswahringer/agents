// Package client calls the server's API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
)

// Client calls the server that listens on a socket.
type Client struct {
	socket string
	http   *http.Client
}

// New returns a client for the server on the socket.
func New(socket string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", socket)
	}
	return &Client{socket: socket, http: &http.Client{
		Timeout:   time.Minute, // the server may have to fetch the project first
		Transport: &http.Transport{DialContext: dial},
	}}
}

// Submit hands in one unit.
func (c *Client) Submit(ctx context.Context, in api.Submission) (receipt api.Receipt, err error) {
	body, err := json.Marshal(in)
	if err != nil {
		return receipt, err
	}
	// The host is not used: every request goes to the socket.
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://flume"+api.Units, bytes.NewReader(body))
	if err != nil {
		return receipt, err
	}
	request.Header.Set("Content-Type", "application/json")
	answer, err := c.http.Do(request)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return receipt, fmt.Errorf("no flume server on %s; start one with: flume serve", c.socket)
	}
	if err != nil {
		return receipt, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		var refused api.Error
		if err := json.NewDecoder(answer.Body).Decode(&refused); err != nil || refused.Error == "" {
			return receipt, fmt.Errorf("the server answered %s", answer.Status)
		}
		return receipt, errors.New(refused.Error)
	}
	return receipt, json.NewDecoder(answer.Body).Decode(&receipt)
}

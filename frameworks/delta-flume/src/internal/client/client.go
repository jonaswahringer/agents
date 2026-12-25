// Package client calls the server's API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
)

// Client calls one server with one token.
type Client struct {
	server, secret string
	http           *http.Client
}

// New returns a client for the server at an address such as
// http://127.0.0.1:7420.
func New(server, secret string) (*Client, error) {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
		return nil, fmt.Errorf("server %q: want an address such as http://127.0.0.1:7420", server)
	}
	// Each request gets its own connection. One that is kept can belong to a
	// server that has stopped since, and a request on it would just fail.
	fresh := http.DefaultTransport.(*http.Transport).Clone()
	fresh.DisableKeepAlives = true
	return &Client{server: u.Scheme + "://" + u.Host, secret: secret, http: &http.Client{
		Transport: fresh,
		// A token must not follow a redirect to somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

const (
	// quick is how long most requests may take. The server may have to fetch
	// a project first.
	quick = time.Minute
	// slow is for adding a project, which the server clones.
	slow = 15 * time.Minute
)

// Trigger hands in one piece of work.
func (c *Client) Trigger(ctx context.Context, in api.Trigger) (receipt api.Receipt, err error) {
	return receipt, c.call(ctx, quick, http.MethodPost, api.Triggers, in, &receipt)
}

// Units are the units that are not finished, or all of them.
func (c *Client) Units(ctx context.Context, all bool) (units []api.Unit, err error) {
	path := api.Units
	if all {
		path += "?all=1"
	}
	return units, c.call(ctx, quick, http.MethodGet, path, nil, &units)
}

// Retry queues a failed unit again.
func (c *Client) Retry(ctx context.Context, in api.Retried) error {
	return c.call(ctx, quick, http.MethodPost, api.Retry, in, nil)
}

// Sync reports on this node and returns what it should be doing.
func (c *Client) Sync(ctx context.Context, report api.Report) (plan api.Plan, err error) {
	return plan, c.call(ctx, quick, http.MethodPost, api.Sync, report, &plan)
}

// Done says that the agent of a run on this node is finished.
func (c *Client) Done(ctx context.Context, run api.Run) error {
	return c.call(ctx, quick, http.MethodPost, api.Done, run, nil)
}

// Ask hands on a question from the agent of a run on this node.
func (c *Client) Ask(ctx context.Context, asked api.Asked) error {
	return c.call(ctx, quick, http.MethodPost, api.Ask, asked, nil)
}

// HandIn records an output of a run on this node.
func (c *Client) HandIn(ctx context.Context, o api.HandedIn) error {
	return c.call(ctx, quick, http.MethodPost, api.Output, o, nil)
}

// Vessels are all vessel types that are in use, with their instances.
func (c *Client) Vessels(ctx context.Context) (all []api.Vessel, err error) {
	return all, c.call(ctx, quick, http.MethodGet, api.Vessels, nil, &all)
}

// AddProject lets the server work in a project.
func (c *Client) AddProject(ctx context.Context, p project.Project) error {
	return c.call(ctx, slow, http.MethodPost, api.Projects, p, nil)
}

// Projects are the projects the server works in.
func (c *Client) Projects(ctx context.Context) (all []project.Project, err error) {
	return all, c.call(ctx, quick, http.MethodGet, api.Projects, nil, &all)
}

// AddToken makes a token and returns its secret.
func (c *Client) AddToken(ctx context.Context, name string, kind access.Kind) (string, error) {
	var made api.Secret
	err := c.call(ctx, quick, http.MethodPost, api.Tokens, api.NewToken{Name: name, Kind: kind}, &made)
	return made.Secret, err
}

// Tokens are all tokens, without their secrets.
func (c *Client) Tokens(ctx context.Context) (all []access.Token, err error) {
	return all, c.call(ctx, quick, http.MethodGet, api.Tokens, nil, &all)
}

// RemoveToken makes a token stop working.
func (c *Client) RemoveToken(ctx context.Context, name string) error {
	return c.call(ctx, quick, http.MethodDelete, api.Tokens+"/"+url.PathEscape(name), nil, nil)
}

// AddPushDevice lets a device get messages, and returns the key it needs to
// read them.
func (c *Client) AddPushDevice(ctx context.Context, name, address string) (key string, err error) {
	var made api.Secret
	err = c.call(ctx, quick, http.MethodPost, api.PushDevices, api.NewPushDevice{Name: name, Address: address}, &made)
	return made.Secret, err
}

// PushDevices are the names of the devices that get messages.
func (c *Client) PushDevices(ctx context.Context) (names []string, err error) {
	return names, c.call(ctx, quick, http.MethodGet, api.PushDevices, nil, &names)
}

// RemovePushDevice makes a device get no more messages.
func (c *Client) RemovePushDevice(ctx context.Context, name string) error {
	return c.call(ctx, quick, http.MethodDelete, api.PushDevices+"/"+url.PathEscape(name), nil, nil)
}

// TestPush sends a message to one device, or to all of them without a name.
func (c *Client) TestPush(ctx context.Context, name string) error {
	return c.call(ctx, quick, http.MethodPost, api.PushTest, api.PushTested{Name: name}, nil)
}

// Invite makes a link that lets one browser into the inbox.
func (c *Client) Invite(ctx context.Context, name string) (link string, err error) {
	var made api.Invite
	err = c.call(ctx, quick, http.MethodPost, api.Invites, api.NewInvite{Name: name}, &made)
	if strings.HasPrefix(made.Link, "/") {
		made.Link = c.server + made.Link
	}
	return made.Link, err
}

// Me is the token this client uses.
func (c *Client) Me(ctx context.Context) (token access.Token, err error) {
	return token, c.call(ctx, quick, http.MethodGet, api.Me, nil, &token)
}

// Refused is the error when the server answered no, and would again.
type Refused struct{ why string }

func (r *Refused) Error() string { return r.why }

// call makes one request. in is sent as JSON unless it is nil, and the answer
// is read into out unless that is nil.
func (c *Client) call(ctx context.Context, limit time.Duration, method, path string, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var body io.Reader
	if in != nil {
		text, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(text)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.server+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.secret)
	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	answer, err := c.http.Do(request)
	if errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("no server answers on %s; start one with: delta-flume serve", c.server)
	}
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		var refused api.Error
		if err := json.NewDecoder(answer.Body).Decode(&refused); err != nil || refused.Error == "" {
			return fmt.Errorf("%s answered %s", c.server, answer.Status)
		}
		// The server's own trouble can pass, and so can a token that it does
		// not know. Neither is an answer.
		if answer.StatusCode >= 500 || answer.StatusCode == http.StatusUnauthorized {
			return errors.New(refused.Error)
		}
		return &Refused{refused.Error}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(answer.Body).Decode(out); err != nil {
		return fmt.Errorf("read the answer of %s: %w", c.server, err)
	}
	return nil
}

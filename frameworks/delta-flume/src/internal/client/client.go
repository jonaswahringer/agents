// Package client calls the server's API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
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
	// In a private network, a computer that is on answers sooner than this.
	fresh.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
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
	return c.whole(made.Link), err
}

// whole completes a link of a server that does not know its own address.
func (c *Client) whole(link string) string {
	if strings.HasPrefix(link, "/") {
		return c.server + link
	}
	return link
}

// AskToJoin asks the user to let this client in, whose secret is a new one. It
// fails when the link leads to another server than this client's. Someone in
// between could ask there for a computer of their own, and hand on that link
// and code, which would match.
func (c *Client) AskToJoin(ctx context.Context, name string) (asked api.Joining, err error) {
	err = c.call(ctx, quick, http.MethodPost, api.Join, api.AskToJoin{Name: name}, &asked)
	if err == nil && (asked.Link == "" || asked.Code == "") {
		err = c.notOurs()
	}
	if err != nil {
		return asked, err
	}
	asked.Link = c.whole(asked.Link)
	if own := origin(asked.Link); own != origin(c.server) {
		return api.Joining{}, fmt.Errorf("the server at %s says that its address is %s; if you know that one, use it instead", c.server, own)
	}
	return asked, nil
}

// origin is the part of an address that names the server, always written in
// the same way.
func origin(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Host)
	if port := map[string]string{"http": ":80", "https": ":443"}[u.Scheme]; port != "" {
		host = strings.TrimSuffix(host, port)
	}
	return u.Scheme + "://" + host
}

// Joined says what became of that.
func (c *Client) Joined(ctx context.Context) (is api.Joined, err error) {
	return is, c.call(ctx, quick, http.MethodGet, api.Join, nil, &is)
}

// Version is the version of the server's program. An older server fails with
// NotOurs, because it cannot tell.
func (c *Client) Version(ctx context.Context) (string, error) {
	var is api.Versioned
	err := c.call(ctx, quick, http.MethodGet, api.Version, nil, &is)
	return is.Version, err
}

// Me is the token this client uses.
func (c *Client) Me(ctx context.Context) (token access.Token, err error) {
	err = c.call(ctx, quick, http.MethodGet, api.Me, nil, &token)
	if err == nil && token.Name == "" {
		err = c.notOurs()
	}
	return token, err
}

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
	if err != nil {
		return c.unreached(err)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		var refused api.Error
		if err := json.NewDecoder(answer.Body).Decode(&refused); err != nil || refused.Error == "" {
			return c.strange(answer.StatusCode)
		}
		// The server's own trouble can pass, and so can a token that it does
		// not know. Neither is a refusal.
		switch {
		case answer.StatusCode >= 500:
			return fmt.Errorf("the server has a problem: %s", refused.Error)
		case answer.StatusCode == http.StatusUnauthorized:
			return &Unknown{refused.Error}
		}
		return &Refused{refused.Error}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(answer.Body).Decode(out); err != nil {
		return fmt.Errorf("%w (%w)", c.notOurs(), err)
	}
	return nil
}

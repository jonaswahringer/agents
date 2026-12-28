package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Agent calls the node that an agent runs on.
type Agent struct{ client *Client }

// ErrNoAgent: these commands are only for agents.
var ErrNoAgent = errors.New("only an agent that delta-flume started can use this")

// NewAgent returns the client for the agent whose environment this is.
func NewAgent() (*Agent, error) {
	address, pass := os.Getenv("DELTA_FLUME_AGENT"), os.Getenv("DELTA_FLUME_PASS")
	if address == "" || pass == "" {
		return nil, ErrNoAgent
	}
	c, err := New(address, pass)
	if err != nil {
		return nil, err
	}
	// A sandbox lets nothing out except through its proxy. Go does not use a
	// proxy for loopback by itself.
	if proxy := os.Getenv("HTTP_PROXY"); proxy != "" {
		through, err := url.Parse(proxy)
		if err != nil {
			return nil, err
		}
		c.http.Transport = &http.Transport{Proxy: http.ProxyURL(through)}
	}
	return &Agent{c}, nil
}

// Done says that the agent is finished.
func (a *Agent) Done(ctx context.Context) error {
	return a.client.call(ctx, quick, http.MethodPost, api.AgentDone, nil, nil)
}

// Ask asks a human something, and ends the run.
func (a *Agent) Ask(ctx context.Context, question string) error {
	return a.client.call(ctx, quick, http.MethodPost, api.AgentAsk, api.Question{Question: question}, nil)
}

// PR opens the unit's pull request or updates it, and returns its address.
func (a *Agent) PR(ctx context.Context, c api.Change) (string, error) {
	return a.handIn(ctx, api.AgentPR, c)
}

// Report publishes a report and returns its address.
func (a *Agent) Report(ctx context.Context, d api.Document) (string, error) {
	return a.handIn(ctx, api.AgentReport, d)
}

// Vessels are the vessels that work can go to.
func (a *Agent) Vessels(ctx context.Context) (all []api.Vessel, err error) {
	return all, a.client.call(ctx, quick, http.MethodGet, api.AgentVessels, nil, &all)
}

// Propose proposes to hand in work for another vessel.
func (a *Agent) Propose(ctx context.Context, to unit.Route) error {
	return a.client.call(ctx, quick, http.MethodPost, api.AgentPropose, to, nil)
}

func (a *Agent) handIn(ctx context.Context, path string, in any) (string, error) {
	var link api.Link
	err := a.client.call(ctx, slow, http.MethodPost, path, in, &link)
	return link.URL, err
}

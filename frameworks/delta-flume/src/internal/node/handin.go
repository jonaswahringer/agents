package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
)

// The agent itself can reach neither origin nor a report store. The node hands
// in for it, with the user's logins, and only what belongs to its unit.

func (n *Node) pullRequest(r *http.Request, a *agent) (any, error) {
	var in api.Change
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || strings.ContainsAny(title, "\r\n") || strings.TrimSpace(in.Body) == "" {
		return nil, errors.New("a pull request needs a title of one line, and a description")
	}
	if err := a.may(output.PullRequest); err != nil {
		return nil, err
	}
	if n.PullRequests == nil {
		return nil, errors.New("this machine cannot open pull requests")
	}
	clone := n.clones.of(a.Repo, a.Key.Project)
	base, err := clone.Default(r.Context())
	if err != nil {
		return nil, err
	}
	if _, err := clone.Hand(r.Context(), n.place(a.Branch).repo(), a.Branch); err != nil {
		return nil, err
	}
	url, err := n.PullRequests.Propose(r.Context(), output.Proposal{Origin: a.Repo, Branch: a.Branch, Base: base, Title: title, Body: in.Body})
	if err != nil {
		return nil, err
	}
	return n.handedIn(r.Context(), a, output.PullRequest, url)
}

var fileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func (n *Node) report(r *http.Request, a *agent) (any, error) {
	var in api.Document
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	if !fileName.MatchString(in.Name) || in.Text == "" {
		return nil, errors.New("a report needs a file with a plain name, such as findings.html, and something in it")
	}
	if err := a.may(output.Report); err != nil {
		return nil, err
	}
	if n.Reports == nil {
		return nil, errors.New("this machine has no report store; put what matters into the pull request")
	}
	// A report store can tell from the path that it is a new version.
	file := filepath.Join(n.place(a.Branch).folder, "reports", in.Name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(in.Text), 0o600)); err != nil {
		return nil, err
	}
	url, err := n.Reports.Publish(r.Context(), file)
	if err != nil {
		return nil, err
	}
	return n.handedIn(r.Context(), a, output.Report, url)
}

// may says whether the agent's vessel produces this kind of output.
func (a *agent) may(kind string) error {
	if !slices.Contains(a.Outputs, kind) {
		return fmt.Errorf("this vessel does not hand in a %s, only: %s", kind, strings.Join(a.Outputs, ", "))
	}
	return nil
}

// handedIn tells the server where an output is.
func (n *Node) handedIn(ctx context.Context, a *agent, kind, url string) (any, error) {
	n.Log.Info("handed in", "key", a.Key.String(), "kind", kind, "url", url)
	return api.Link{URL: url}, insist(ctx, func(ctx context.Context) error {
		return n.Server.HandIn(ctx, api.HandedIn{Run: a.Run, Kind: kind, URL: url})
	})
}

// insist tells the server something that the agent needs an answer to. The
// server may be away for a moment, such as for an update.
func insist(ctx context.Context, tell func(context.Context) error) error {
	for wait := time.Second; ; wait *= 2 {
		if err := tell(ctx); err == nil || isRefusal(err) || wait > 16*time.Second {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

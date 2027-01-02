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

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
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
	guarded := ci
	if a.MayChangeCI {
		guarded = nil
	}
	commit, err := clone.Take(r.Context(), in.Pack, a.Branch, guarded)
	if err == nil {
		err = clone.Push(r.Context(), a.Branch, commit, guarded)
	}
	if errors.Is(err, repo.ErrGuarded) {
		return nil, fmt.Errorf("%w. It is what runs in the project's CI, and there it must be as on the default branch. If you have not touched it, run: git fetch origin && git merge origin/HEAD. If the work cannot do without, ask a human to allow it with may_change_ci in the instance file", err)
	} else if err != nil {
		return nil, err
	}
	url, err := n.PullRequests.Propose(r.Context(), output.Proposal{Origin: a.Repo, Branch: a.Branch, Base: base, Title: title, Body: in.Body})
	if err != nil {
		return nil, err
	}
	return n.handedIn(r, a, output.PullRequest, url)
}

// ci is what says, on the services that people use, what runs in a project's
// CI. A service runs it as soon as it is pushed, with the project's secrets.
var ci = []string{
	".github", ".gitlab-ci.yml", ".gitlab", ".circleci", ".buildkite", ".travis.yml", ".woodpecker", ".woodpecker.yml", ".drone.yml",
	".forgejo", ".gitea", "azure-pipelines.yml", "bitbucket-pipelines.yml", "Jenkinsfile",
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
		return nil, errors.New("this machine has no report store. Put what matters into your pull request, or if there is none, ask a human with flume ask to give this machine a report store, and say briefly what you found")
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
	return n.handedIn(r, a, output.Report, url)
}

// vessels are only for an agent that sends work to them. They say what goes on
// in every project.
func (n *Node) vessels(r *http.Request, a *agent) (any, error) {
	if err := a.may(output.Route); err != nil {
		return nil, err
	}
	return n.Server.Vessels(r.Context())
}

func (n *Node) propose(r *http.Request, a *agent) (any, error) {
	var to unit.Route
	if err := json.NewDecoder(r.Body).Decode(&to); err != nil {
		return nil, err
	}
	if err := a.may(output.Route); err != nil {
		return nil, err
	}
	n.Log.Info("proposed", "key", a.Key.String(), "to", to.Key.String())
	return struct{}{}, n.says(r, a, func(ctx context.Context) error {
		return n.Server.HandIn(ctx, api.HandedIn{Run: a.Run, Kind: output.Route, Route: to})
	}, false)
}

// may says whether the agent's vessel produces this kind of output.
func (a *agent) may(kind string) error {
	if a.hasSaid() {
		return errSaid
	}
	if !slices.Contains(a.Outputs, kind) {
		return fmt.Errorf("this vessel does not hand in a %s, only: %s", kind, strings.Join(a.Outputs, ", "))
	}
	return nil
}

// handedIn tells the server where an output is.
func (n *Node) handedIn(r *http.Request, a *agent, kind, url string) (any, error) {
	n.Log.Info("handed in", "key", a.Key.String(), "kind", kind, "url", url)
	return api.Link{URL: url}, n.says(r, a, func(ctx context.Context) error {
		return n.Server.HandIn(ctx, api.HandedIn{Run: a.Run, Kind: kind, URL: url})
	}, false)
}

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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/repo"
	"github.com/jonaswahringer/delta-flume/src/internal/steps"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// The agent itself can reach neither origin nor a report store. The node hands
// in for it, with the user's logins, and only what belongs to its unit. First
// it holds what the agent gives it, until the check and the review are through.

func (n *Node) pullRequest(r *http.Request, a *agent) (any, error) {
	var in api.Change
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || strings.ContainsAny(title, "\r\n") || strings.TrimSpace(in.Body) == "" {
		return nil, errors.New("a pull request needs a title of one line, and a description")
	}
	if utf8.RuneCountInString(title) > 250 || len(in.Body) > 60_000 {
		return nil, errors.New("the title may have 250 characters, and the description 60,000; put more into a report")
	}
	if err := a.may(output.PullRequest); err != nil {
		return nil, err
	}
	if n.PullRequests == nil {
		return nil, errors.New("this machine cannot open pull requests")
	}
	commit, err := n.clones.of(a.Repo, a.Key.Project).Take(r.Context(), in.Pack, a.Branch, a.guarded())
	if err != nil {
		return nil, helped(err)
	}
	return struct{}{}, a.says(func(p *steps.Progress) {
		p.HoldChange(steps.Change{Commit: commit, Title: title, Body: in.Body})
	}, false)
}

// helped says what an agent can do about a change that is refused.
func helped(err error) error {
	if errors.Is(err, repo.ErrGuarded) {
		return fmt.Errorf("%w. It is what runs in the project's CI, and there it must be as on the default branch. If you have not touched it, run: git fetch origin && git merge origin/HEAD. If the work cannot do without, ask a human to allow it with may_change_ci in the instance file", err)
	}
	return err
}

// guarded are the files that the agent may not change.
func (a *agent) guarded() []string {
	if a.MayChangeCI {
		return nil
	}
	return ci
}

// ci is what says, on the services that people use, what runs in a project's
// CI. A service runs it as soon as it is pushed, with the project's secrets.
var ci = []string{
	".github", ".gitlab-ci.yml", ".gitlab", ".circleci", ".buildkite", ".travis.yml", ".woodpecker", ".woodpecker.yml", ".drone.yml",
	".forgejo", ".gitea", "azure-pipelines.yml", "bitbucket-pipelines.yml", "Jenkinsfile",
}

var fileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// report publishes a report at once, because a pull request can link to it. The
// server hears of it after the review.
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
	file := n.place(a.Branch).report(in.Name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(in.Text), 0o600)); err != nil {
		return nil, err
	}
	url, err := n.Reports.Publish(r.Context(), file)
	if err != nil {
		return nil, err
	}
	return api.Link{URL: url}, a.says(func(p *steps.Progress) {
		p.HoldReport(steps.Report{Name: in.Name, URL: url, Sum: sum(in.Text)})
	}, false)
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
	return struct{}{}, a.says(func(p *steps.Progress) { p.HoldRoute(to) }, false)
}

// handIn brings everything that is held to where it belongs, and tells the
// server. It can be done again when it was cut off: the same commit, pull
// request, report or route then stays one. found is what only the agent can put
// right.
func (n *Node) handIn(ctx context.Context, a *agent) (found []string, err error) {
	p := a.now()
	var outputs []api.HandedIn
	for _, r := range p.Held.Reports {
		outputs = append(outputs, api.HandedIn{Run: a.Run, Kind: output.Report, URL: r.URL})
	}
	for _, r := range p.Held.Routes {
		outputs = append(outputs, api.HandedIn{Run: a.Run, Kind: output.Route, Route: r})
	}
	if p.Held.Change != nil {
		url, err := n.open(ctx, a, *p.Held.Change, p.Remarks)
		if isAgents(err) {
			return []string{helped(err).Error()}, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the pull request could not be opened: %w", err)
		}
		outputs = append(outputs, api.HandedIn{Run: a.Run, Kind: output.PullRequest, URL: url})
	} else if len(p.Remarks) > 0 {
		a.log.Info("the review has remarks", "remarks", p.Remarks)
	}
	for _, o := range outputs {
		err := n.tell(ctx, func(ctx context.Context) error { return n.Server.HandIn(ctx, o) })
		switch {
		case isRefusal(err) && !strings.Contains(err.Error(), unit.ErrOldRun.Error()):
			found = append(found, err.Error())
		case err != nil:
			return nil, err
		default:
			where := o.URL
			if o.Kind == output.Route {
				where = o.Route.Key.String()
			}
			a.log.Info("handed in", "kind", o.Kind, "where", where)
		}
	}
	return found, nil
}

// open pushes a change and opens its pull request, or updates the one that is
// open. Origin can be away for a moment.
func (n *Node) open(ctx context.Context, a *agent, c steps.Change, remarks []string) (url string, err error) {
	clone := n.clones.of(a.Repo, a.Key.Project)
	for try := 1; ; try++ {
		if err = clone.Push(ctx, a.Branch, c.Commit, a.guarded()); err == nil {
			var base string
			if base, err = clone.Default(ctx); err == nil {
				url, err = n.PullRequests.Propose(ctx, output.Proposal{Origin: a.Repo, Branch: a.Branch, Base: base, Title: c.Title, Body: a.signed(c.Body, remarks)})
			}
		}
		if err == nil || isAgents(err) || try == tries {
			return url, err
		}
		a.log.Warn("cannot open the pull request yet", "try", try, "error", err)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Duration(try) * pause):
		}
	}
}

// isAgents: the change itself is why it was refused.
func isAgents(err error) bool {
	return errors.Is(err, repo.ErrGuarded) || errors.Is(err, repo.ErrOthers) || errors.Is(err, repo.ErrNothingNew)
}

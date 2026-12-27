// Package github opens pull requests on GitHub and says how they are doing. It
// uses gh, with the login gh has on this machine.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// GitHub talks to GitHub.
type GitHub struct {
	// Program is the path of gh.
	Program string
}

// Find looks for gh on the PATH.
func Find() (GitHub, error) {
	program, err := exec.LookPath("gh")
	if err != nil {
		return GitHub{}, errors.New("GitHub's gh is not installed on this machine, or not on the PATH")
	}
	return GitHub{program}, nil
}

// Propose opens a pull request for a branch that is on origin, or updates the
// open one, and returns its address.
func (g GitHub) Propose(ctx context.Context, p output.Proposal) (url string, err error) {
	repo, err := name(p.Origin)
	if err != nil {
		return "", err
	}
	// A fork can have a branch of the same name, with someone else's commits.
	url, err = g.run(ctx, "", "pr", "list", "--repo", repo, "--head", p.Branch, "--state", "open", "--limit", "100",
		"--json", "url,isCrossRepository", "--jq", `[.[] | select(.isCrossRepository | not)][0].url // ""`)
	if err != nil {
		return "", err
	}
	if url != "" {
		_, err := g.run(ctx, p.Body, "pr", "edit", url, "--title", p.Title, "--body-file", "-")
		return url, err
	}
	out, err := g.run(ctx, p.Body, "pr", "create", "--repo", repo, "--head", p.Branch, "--base", p.Base, "--title", p.Title, "--body-file", "-")
	if err != nil {
		return "", err
	}
	url = out[strings.LastIndex(out, "\n")+1:]
	if !strings.HasPrefix(url, "https://") {
		return "", fmt.Errorf("gh did not print the address of the pull request: %q", out)
	}
	return url, nil
}

var address = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://github\.com/)([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)

// name is owner/name of a repository's address.
func name(origin string) (string, error) {
	parts := address.FindStringSubmatch(origin)
	if parts == nil {
		return "", fmt.Errorf("%s is not a repository on GitHub", origin)
	}
	return parts[1], nil
}

// Status is how a pull request is doing.
func (g GitHub) Status(ctx context.Context, url string) (s output.Status, err error) {
	pr, err := g.view(ctx, url)
	if err != nil {
		return s, err
	}
	s.Version = pr.HeadRefOid
	switch pr.State {
	case "MERGED":
		s.State = output.Accepted
		return s, nil
	case "CLOSED":
		s.State = output.TurnedDown
		return s, nil
	}
	if pr.Mergeable == "CONFLICTING" {
		s.State, s.Problem = output.Broken, conflict
		return s, nil
	}
	result := pr.result()
	if result == failed {
		// It can be an old run of a check that has run again since.
		checks, err := g.checks(ctx, url)
		if err != nil {
			return s, err
		}
		if red := red(checks); len(red) > 0 {
			s.State, s.Problem = output.Broken, "These checks failed: "+strings.Join(names(red), ", ")+"."
			return s, nil
		}
		result = passed
		if slices.ContainsFunc(checks, func(c check) bool { return c.Bucket == "pending" }) {
			result = running
		}
	}
	if result == running || pr.Mergeable != "MERGEABLE" { // GitHub works that out after a push
		s.State = output.Pending
		return s, nil
	}
	s.State, s.Unchecked = output.Good, !slices.ContainsFunc(pr.StatusCheckRollup, run.succeeded)
	return s, nil
}

// Accept merges a pull request the way its repository merges by default. It
// refuses when someone has pushed since the output's version.
func (g GitHub) Accept(ctx context.Context, o unit.Output) error {
	repo := pull.FindStringSubmatch(o.URL)
	if repo == nil {
		return fmt.Errorf("%s is not a pull request on GitHub", o.URL)
	}
	if o.Version == "" {
		return errors.New("nobody knows which version this would merge; look again in a moment")
	}
	method, err := g.run(ctx, "", "repo", "view", repo[1], "--json", "viewerDefaultMergeMethod", "--jq", ".viewerDefaultMergeMethod")
	if err != nil {
		return err
	}
	how, ok := map[string]string{"MERGE": "--merge", "SQUASH": "--squash", "REBASE": "--rebase"}[method]
	if !ok {
		return fmt.Errorf("gh names a way to merge that this program does not know: %q", method)
	}
	// From here on it has to end well, even when nobody waits for the answer.
	ctx = context.WithoutCancel(ctx)
	_, failed := g.run(ctx, "", "pr", "merge", o.URL, how, "--match-head-commit", o.Version)
	// Where something is still missing, such as a review, gh tells GitHub to
	// merge later. That would take any newer version as well. It can have done
	// so even when its answer got lost.
	later, asked := g.run(ctx, "", "pr", "view", o.URL, "--json", "autoMergeRequest", "--jq", ".autoMergeRequest != null")
	if asked == nil && later != "true" {
		return failed
	}
	_, still := g.run(ctx, "", "pr", "merge", o.URL, "--disable-auto")
	if err := errors.Join(failed, asked, still); err != nil {
		return err
	}
	return errors.New("GitHub does not merge this yet, because its repository asks for more, such as a review; accept it again after that")
}

// Belongs says whether a pull request is in the repository that a project is
// cloned from. That one can have another name by now.
func (g GitHub) Belongs(ctx context.Context, origin, url string) (bool, error) {
	parts := pull.FindStringSubmatch(url)
	repo, err := name(origin)
	if parts == nil || err != nil {
		return false, nil
	}
	if strings.EqualFold(parts[1], repo) {
		return true, nil
	}
	now, err := g.run(ctx, "", "repo", "view", repo, "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	return strings.EqualFold(parts[1], now), err
}

// TurnDown closes a pull request.
func (g GitHub) TurnDown(ctx context.Context, o unit.Output) error {
	_, err := g.run(ctx, "", "pr", "close", o.URL)
	return err
}

const conflict = "It conflicts with the default branch."

// view is a pull request with every check that has run for its newest commit.
type view struct {
	State             string
	HeadRefOid        string
	Mergeable         string
	StatusCheckRollup []run
}

// run is a check run, which has a status and a conclusion, or the older commit
// status, which has a state.
type run struct{ Status, Conclusion, State string }

// succeeded is false for a check that was skipped: it has not looked.
func (r run) succeeded() bool { return r.Conclusion == "SUCCESS" || r.State == "SUCCESS" }

func (g GitHub) view(ctx context.Context, url string) (v view, err error) {
	text, err := g.run(ctx, "", "pr", "view", url, "--json", "state,headRefOid,mergeable,statusCheckRollup")
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return v, fmt.Errorf("read what gh says about %s: %w", url, err)
	}
	return v, nil
}

type result int

const (
	passed result = iota
	running
	failed
)

func (v view) result() (worst result) {
	for _, r := range v.StatusCheckRollup {
		worst = max(worst, r.result())
	}
	return worst
}

func (r run) result() result {
	switch {
	case slices.Contains([]string{"SUCCESS", "NEUTRAL", "SKIPPED"}, r.Conclusion+r.State):
		return passed
	case r.State == "" && r.Status != "COMPLETED", r.Conclusion == "STALE", r.State == "PENDING", r.State == "EXPECTED":
		return running
	}
	return failed
}

// check is the newest run of one check. Its bucket is pass, fail, pending,
// skipping or cancel.
type check struct{ Name, Workflow, Bucket, Link, Description string }

func (g GitHub) checks(ctx context.Context, url string) (all []check, err error) {
	text, err := g.run(ctx, "", "pr", "checks", url, "--json", "name,workflow,bucket,link,description")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		return nil, fmt.Errorf("read what gh says about the checks of %s: %w", url, err)
	}
	return all, nil
}

func red(checks []check) (red []check) {
	for _, c := range checks {
		if c.Bucket == "fail" || c.Bucket == "cancel" {
			red = append(red, c)
		}
	}
	return red
}

func names(checks []check) []string {
	all := make([]string, len(checks))
	for i, c := range checks {
		all[i] = c.Name
	}
	return all
}

var (
	pull = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/pull/\d+$`)
	job  = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/actions/runs/\d+/job/(\d+)`)
)

// Explain says why the checks of a pull request failed: the end of the log for
// a job of GitHub's own, and for any other what it says about itself. An agent
// cannot look them up itself.
func (g GitHub) Explain(ctx context.Context, url string) (string, error) {
	pr, err := g.view(ctx, url)
	if err != nil {
		return "", err
	}
	if pr.Mergeable == "CONFLICTING" {
		return conflict, nil
	}
	repo := pull.FindStringSubmatch(url)
	if repo == nil {
		return "", fmt.Errorf("%s is not a pull request on GitHub", url)
	}
	checks, err := g.checks(ctx, url)
	if err != nil {
		return "", err
	}
	var (
		text strings.Builder
		said map[string]string
		logs int
	)
	text.WriteString("These checks failed:")
	for i, c := range red(checks) {
		if i == maxChecks {
			text.WriteString("\n\n- and more")
			break
		}
		fmt.Fprintf(&text, "\n\n- %s", strings.TrimSpace(c.Name+" "+c.Link))
		why := c.Description
		// Anyone who can set a status can link to a log elsewhere.
		if parts := job.FindStringSubmatch(c.Link); parts != nil && strings.EqualFold(parts[1], repo[1]) {
			if logs++; logs <= maxLogs {
				// Without the log, the name and the address have to do.
				why, _ = g.run(ctx, "", "run", "view", "--repo", repo[1], "--job", parts[2], "--log-failed")
			}
		} else if why == "" {
			if said == nil {
				said = g.said(ctx, repo[1], pr.HeadRefOid)
			}
			why = said[c.Name]
		}
		if why != "" {
			fmt.Fprintf(&text, "\n\n%s", end(why))
		}
	}
	return text.String(), nil
}

// An agent repairs a few checks at a time, and reads all of this.
const (
	maxChecks = 20
	maxLogs   = 3
)

const maxLog = 6000

// end is the part of a log that says what went wrong.
func end(log string) string {
	if len(log) <= maxLog {
		return log
	}
	return "…" + strings.ToValidUTF8(log[len(log)-maxLog:], "")
}

// said is what the check runs of a commit say about themselves, by name.
// Without an answer it is empty, and the names have to do.
func (g GitHub) said(ctx context.Context, repo, version string) map[string]string {
	said := map[string]string{}
	text, err := g.run(ctx, "", "api", "repos/"+repo+"/commits/"+version+"/check-runs?per_page=100")
	if err != nil {
		return said
	}
	var answer struct {
		CheckRuns []struct {
			Name   string
			Output struct{ Title, Summary string }
		} `json:"check_runs"`
	}
	json.Unmarshal([]byte(text), &answer)
	for _, c := range answer.CheckRuns {
		said[c.Name] = strings.TrimSpace(c.Output.Title + "\n" + c.Output.Summary)
	}
	return said
}

func (g GitHub) run(ctx context.Context, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, g.Program, args...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	if ctx.Err() != nil {
		err = errors.New("it took too long")
	}
	if err != nil {
		return "", fmt.Errorf("gh %s %s: %w", args[0], args[1], err)
	}
	return strings.TrimSpace(string(out)), nil
}

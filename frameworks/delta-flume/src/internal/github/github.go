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
	url, err = g.run(ctx, "", "pr", "list", "--repo", repo, "--head", p.Branch, "--state", "open", "--json", "url", "--jq", `.[0].url // ""`)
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
	text, err := g.run(ctx, "", "pr", "view", url, "--json", "state,headRefOid,mergeable,statusCheckRollup")
	if err != nil {
		return s, err
	}
	var pr struct {
		State             string
		HeadRefOid        string
		Mergeable         string
		StatusCheckRollup []check
	}
	if err := json.Unmarshal([]byte(text), &pr); err != nil {
		return s, fmt.Errorf("read what gh says about %s: %w", url, err)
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
	s.Checked = len(pr.StatusCheckRollup) > 0
	var red []check
	for _, c := range pr.StatusCheckRollup {
		switch c.result() {
		case failed:
			red = append(red, c)
		case running:
			s.State = output.Pending
		}
	}
	switch {
	case pr.Mergeable == "CONFLICTING":
		s.State, s.Problem = output.Broken, "It conflicts with the default branch."
	case len(red) > 0:
		s.State, s.Problem = output.Broken, g.explain(ctx, url, pr.HeadRefOid, red)
	case s.State == output.Pending, pr.Mergeable != "MERGEABLE": // GitHub works that out after a push
		s.State = output.Pending
	default:
		s.State = output.Good
	}
	return s, nil
}

// check is a check run, which has a status and a conclusion, or the older
// commit status, which has a state.
type check struct {
	Name, Context, Status, Conclusion, State, DetailsURL string
}

type result int

const (
	passed result = iota
	running
	failed
)

func (c check) result() result {
	switch {
	case slices.Contains([]string{"SUCCESS", "NEUTRAL", "SKIPPED", "STALE"}, c.Conclusion+c.State):
		return passed
	case c.State == "" && c.Status != "COMPLETED", c.State == "PENDING", c.State == "EXPECTED":
		return running
	}
	return failed
}

var job = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/actions/runs/\d+/job/(\d+)`)

// explain says which checks failed and why: the end of the log for a job of
// GitHub's own, and for any other what it says about itself. An agent cannot
// look them up itself.
func (g GitHub) explain(ctx context.Context, url, version string, red []check) string {
	var text strings.Builder
	var said map[string]string
	text.WriteString("These checks failed:")
	for _, c := range red {
		fmt.Fprintf(&text, "\n\n- %s%s %s", c.Name, c.Context, c.DetailsURL)
		parts := job.FindStringSubmatch(c.DetailsURL)
		if parts == nil {
			if said == nil {
				said = g.said(ctx, url, version)
			}
			if why := said[c.Name+c.Context]; why != "" {
				fmt.Fprintf(&text, "\n\n%s", end(why))
			}
			continue
		}
		log, err := g.run(ctx, "", "run", "view", "--repo", parts[1], "--job", parts[2], "--log-failed")
		if err != nil {
			continue // the name and the address have to do
		}
		fmt.Fprintf(&text, "\n\n%s", end(log))
	}
	return text.String()
}

const maxLog = 6000

// end is the part of a log that says what went wrong.
func end(log string) string {
	if len(log) <= maxLog {
		return log
	}
	return "…" + strings.ToValidUTF8(log[len(log)-maxLog:], "")
}

var pull = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/pull/\d+$`)

// said is what the checks of a commit say about themselves, by name. Without
// an answer it is empty, and the names have to do.
func (g GitHub) said(ctx context.Context, url, version string) map[string]string {
	said := map[string]string{}
	parts := pull.FindStringSubmatch(url)
	if parts == nil {
		return said
	}
	commit := "repos/" + parts[1] + "/commits/" + version
	var answer struct {
		Statuses  []struct{ Context, Description string }
		CheckRuns []struct {
			Name   string
			Output struct{ Title, Summary string }
		} `json:"check_runs"`
	}
	for _, path := range []string{commit + "/status?per_page=100", commit + "/check-runs?per_page=100"} {
		if text, err := g.run(ctx, "", "api", path); err == nil {
			json.Unmarshal([]byte(text), &answer)
		}
	}
	for _, s := range answer.Statuses {
		said[s.Context] = s.Description
	}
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

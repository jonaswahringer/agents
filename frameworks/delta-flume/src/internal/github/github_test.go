package github

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// fake is a gh that writes down how it was called, and answers with a file
// that has the name of its first two arguments.
func fake(t *testing.T, answers map[string]string) (GitHub, func() string) {
	t.Helper()
	folder := t.TempDir()
	for name, text := range answers {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(folder, "gh")
	script := "#!/bin/sh\ncd '" + folder + "'\n" + `{ echo "$*"; [ "$3" = "" ] || cat; } >> calls
answer=$1-$(echo "$2" | tr / _)
[ -f "$answer" ] && exec cat "$answer"
echo "no answer to $1 $2" >&2; exit 1`
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return GitHub{program}, func() string {
		text, _ := os.ReadFile(filepath.Join(folder, "calls"))
		return string(text)
	}
}

func TestPropose(t *testing.T) {
	p := output.Proposal{Origin: "git@github.com:me/tiro.git", Branch: "b", Base: "main", Title: "T", Body: "the body"}
	g, calls := fake(t, map[string]string{"pr-list": "", "pr-create": "Creating…\nhttps://github.com/me/tiro/pull/1\n"})
	if url, err := g.Propose(t.Context(), p); err != nil || url != "https://github.com/me/tiro/pull/1" {
		t.Errorf("a new one: %q, %v", url, err)
	}
	if got := calls(); !strings.Contains(got, "pr create --repo me/tiro --head b --base main --title T --body-file -\nthe body") {
		t.Errorf("gh was called with:\n%s", got)
	}
	g, calls = fake(t, map[string]string{"pr-list": "https://github.com/me/tiro/pull/1\n", "pr-edit": ""})
	if url, err := g.Propose(t.Context(), p); err != nil || url != "https://github.com/me/tiro/pull/1" {
		t.Errorf("an open one: %q, %v", url, err)
	}
	if got := calls(); !strings.Contains(got, "select(.isCrossRepository | not)") {
		t.Errorf("a fork's pull request can be taken for it:\n%s", got)
	}
	if got := calls(); !strings.Contains(got, "pr edit https://github.com/me/tiro/pull/1 --title T") {
		t.Errorf("gh was called with:\n%s", got)
	}
	g, _ = fake(t, nil)
	if _, err := g.Propose(t.Context(), p); err == nil || !strings.Contains(err.Error(), "no answer to pr list") {
		t.Errorf("gh fails: %v", err)
	}
	p.Origin = "https://gitlab.com/me/tiro"
	if _, err := g.Propose(t.Context(), p); err == nil || !strings.Contains(err.Error(), "not a repository on GitHub") {
		t.Errorf("another host: %v", err)
	}
}

func TestName(t *testing.T) {
	for origin, want := range map[string]string{
		"git@github.com:me/tiro.git": "me/tiro", "https://github.com/me/my.site": "me/my.site", "https://github.com/me/tiro.git/": "me/tiro",
		"ssh://git@github.com/me/tiro": "me/tiro", "https://github.com.evil.com/me/tiro": "", "/some/folder": "", "https://github.com/me": "",
	} {
		if got, _ := name(origin); got != want {
			t.Errorf("%s: got %q, want %q", origin, got, want)
		}
	}
}

const pr1 = "https://github.com/me/tiro/pull/1"

func TestStatus(t *testing.T) {
	const (
		good   = `{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"}`
		skip   = `{"__typename":"CheckRun","name":"bot","status":"COMPLETED","conclusion":"SKIPPED"}`
		runs   = `{"__typename":"CheckRun","name":"test","status":"IN_PROGRESS","conclusion":""}`
		queued = `{"__typename":"StatusContext","context":"old","state":"PENDING"}`
		oldBad = `{"__typename":"StatusContext","context":"old","state":"ERROR"}`
		bad    = `{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE"}`
		red    = `{"name":"lint","bucket":"fail"}`
	)
	for name, tc := range map[string]struct {
		state, mergeable, all, newest string
		want                          output.State
		problem                       string
	}{
		"green":                {"OPEN", "MERGEABLE", good + "," + skip, "", output.Good, ""},
		"one never ended":      {"OPEN", "MERGEABLE", `{"status":"COMPLETED","conclusion":"STALE"}`, "", output.Pending, ""},
		"no checks":            {"OPEN", "MERGEABLE", "", "", output.Good, ""},
		"only a skipped one":   {"OPEN", "MERGEABLE", skip, "", output.Good, ""},
		"an old one is green":  {"OPEN", "MERGEABLE", `{"context":"old","state":"SUCCESS"}`, "", output.Good, ""},
		"one runs":             {"OPEN", "MERGEABLE", good + "," + runs, "", output.Pending, ""},
		"an old one runs":      {"OPEN", "MERGEABLE", queued, "", output.Pending, ""},
		"not known yet":        {"OPEN", "UNKNOWN", good, "", output.Pending, ""},
		"red":                  {"OPEN", "MERGEABLE", good + "," + bad, red, output.Broken, "These checks failed: lint."},
		"an old one is red":    {"OPEN", "UNKNOWN", oldBad, `{"name":"old","bucket":"fail"}`, output.Broken, "These checks failed: old."},
		"one was cancelled":    {"OPEN", "UNKNOWN", bad, `{"name":"lint","bucket":"cancel"}`, output.Broken, "These checks failed: lint."},
		"red while one runs":   {"OPEN", "MERGEABLE", bad + "," + runs, red + `,{"name":"test","bucket":"pending"}`, output.Broken, "These checks failed: lint."},
		"red, and green since": {"OPEN", "MERGEABLE", bad + "," + good, `{"name":"lint","bucket":"pass"}`, output.Good, ""},
		"red, and runs again":  {"OPEN", "MERGEABLE", bad + "," + runs, `{"name":"lint","bucket":"pending"}`, output.Pending, ""},
		"a conflict":           {"OPEN", "CONFLICTING", good, "", output.Broken, conflict},
		"merged":               {"MERGED", "UNKNOWN", bad, "", output.Accepted, ""},
		"closed":               {"CLOSED", "UNKNOWN", "", "", output.TurnedDown, ""},
	} {
		answers := map[string]string{
			"pr-view": `{"state":"` + tc.state + `","headRefOid":"abc","mergeable":"` + tc.mergeable + `","statusCheckRollup":[` + tc.all + `]}`,
		}
		if tc.newest != "" {
			answers["pr-checks"] = "[" + tc.newest + "]"
		}
		g, calls := fake(t, answers)
		s, err := g.Status(t.Context(), pr1)
		unchecked := name == "no checks" || name == "only a skipped one"
		if want := (output.Status{State: tc.want, Version: "abc", Problem: tc.problem, Unchecked: unchecked}); err != nil || s != want {
			t.Errorf("%s: got %+v, %v; want %+v", name, s, err, want)
		}
		if strings.Contains(calls(), "run view") {
			t.Errorf("%s: it reads logs, although nobody asked why", name)
		}
	}
}

func TestDeciding(t *testing.T) {
	for method, how := range map[string]string{"SQUASH": "--squash", "MERGE": "--merge", "REBASE": "--rebase"} {
		g, calls := fake(t, map[string]string{"repo-view": method, "pr-merge": "", "pr-view": "false"})
		if err := g.Accept(t.Context(), unit.Output{URL: pr1, Version: "abc"}); err != nil || !strings.Contains(calls(), "pr merge "+pr1+" "+how+" --match-head-commit abc") {
			t.Errorf("%s: %v, gh was called with:\n%s", method, err, calls())
		}
	}
	g, calls := fake(t, map[string]string{"repo-view": "MERGE", "pr-merge": "", "pr-view": "true"})
	if err := g.Accept(t.Context(), unit.Output{URL: pr1, Version: "abc"}); err == nil || !strings.Contains(calls(), "pr merge "+pr1+" --disable-auto") {
		t.Errorf("GitHub would merge whatever comes: %v, gh was called with:\n%s", err, calls())
	}
	g, calls = fake(t, map[string]string{"repo-view": "MERGE", "pr-merge": ""})
	if err := g.Accept(t.Context(), unit.Output{URL: pr1, Version: "abc"}); err == nil || !strings.Contains(calls(), "pr merge "+pr1+" --disable-auto") {
		t.Errorf("nobody knows whether GitHub would merge whatever comes: %v, gh was called with:\n%s", err, calls())
	}
	g, calls = fake(t, map[string]string{"repo-view": "MERGE", "pr-view": "true"})
	if err := g.Accept(t.Context(), unit.Output{URL: pr1, Version: "abc"}); err == nil || !strings.Contains(calls(), "pr merge "+pr1+" --disable-auto") {
		t.Errorf("the answer to the merge got lost: %v, gh was called with:\n%s", err, calls())
	}
	g, calls = fake(t, map[string]string{"repo-view": "MERGE", "pr-close": ""})
	if err := g.Accept(t.Context(), unit.Output{URL: pr1}); err == nil || calls() != "" {
		t.Errorf("without a version: %v, gh was called with:\n%s", err, calls())
	}
	if err := g.Accept(t.Context(), unit.Output{URL: pr1, Version: "abc"}); err == nil || !strings.Contains(err.Error(), "no answer to pr merge") {
		t.Errorf("GitHub refuses: %v", err)
	}
	if err := g.TurnDown(t.Context(), unit.Output{URL: pr1}); err != nil || !strings.Contains(calls(), "pr close "+pr1) {
		t.Errorf("turning down: %v, gh was called with:\n%s", err, calls())
	}
}

func TestExplain(t *testing.T) {
	check := func(name, link, description string) string {
		return `{"name":"` + name + `","bucket":"fail","link":"` + link + `","description":"` + description + `"}`
	}
	explain := func(mergeable string, checks ...string) (text, calls string) {
		t.Helper()
		g, called := fake(t, map[string]string{
			"pr-view":   `{"state":"OPEN","headRefOid":"abc","mergeable":"` + mergeable + `"}`,
			"pr-checks": "[" + strings.Join(append(checks, `{"name":"fine","bucket":"pass"}`), ",") + "]",
			"api-repos_me_tiro_commits_abc_check-runs?per_page=100": `{"check_runs":[{"name":"deploy","output":{"title":"it did not build","summary":null}}]}`,
			"run-view": strings.Repeat("noise ", maxLog) + "it is broken here",
		})
		text, err := g.Explain(t.Context(), pr1)
		if err != nil {
			t.Fatal(err)
		}
		return text, called()
	}

	if text, _ := explain("CONFLICTING"); text != conflict {
		t.Errorf("a conflict: %q", text)
	}
	const job = "https://github.com/me/tiro/actions/runs/12/job/34"
	text, _ := explain("MERGEABLE", check("lint", job, ""), check("deploy", "https://app.example/1", ""), check("spelling", "", "write readers"))
	for _, want := range []string{"- lint " + job, "it is broken here\n\n- deploy https://app.example/1\n\nit did not build", "- spelling\n\nwrite readers"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in %q", want, text)
		}
	}
	if strings.Contains(text, "fine") {
		t.Error("it names a check that is green")
	}

	// A status can link to anything.
	if _, calls := explain("MERGEABLE", check("evil", "https://github.com/me/private/actions/runs/12/job/34", "")); strings.Contains(calls, "run view") {
		t.Errorf("it read a log of another repository:\n%s", calls)
	}
	many := make([]string, 50)
	for i := range many {
		many[i] = check("lint", job, "")
	}
	text, calls := explain("MERGEABLE", many...)
	if n := strings.Count(calls, "run view"); n != maxLogs || len(text) > maxLogs*maxLog+maxChecks*200 {
		t.Errorf("50 red checks: %d logs, %d bytes", n, len(text))
	}
}

func TestBelongs(t *testing.T) {
	g, calls := fake(t, map[string]string{"repo-view": "me/new-name"})
	for _, tc := range []struct {
		origin, url string
		want        bool
	}{
		{"git@github.com:me/tiro.git", "https://github.com/Me/tiro/pull/1", true},
		{"git@github.com:me/old-name.git", "https://github.com/me/new-name/pull/1", true},
		{"git@github.com:me/tiro.git", "https://github.com/someone/else/pull/1", false},
		{"git@github.com:me/tiro.git", "https://github.com/me/tiro/issues/1", false},
		{"/srv/tiro.git", "https://github.com/me/tiro/pull/1", false},
	} {
		if got, err := g.Belongs(t.Context(), tc.origin, tc.url); err != nil || got != tc.want {
			t.Errorf("%s in %s: got %v, %v\n%s", tc.url, tc.origin, got, err, calls())
		}
	}
}

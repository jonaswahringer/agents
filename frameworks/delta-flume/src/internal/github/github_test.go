package github

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/output"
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

func TestStatus(t *testing.T) {
	const (
		good   = `{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"}`
		skip   = `{"__typename":"CheckRun","name":"bot","status":"COMPLETED","conclusion":"SKIPPED"}`
		runs   = `{"__typename":"CheckRun","name":"test","status":"IN_PROGRESS","conclusion":""}`
		queued = `{"__typename":"StatusContext","context":"old","state":"PENDING"}`
		app    = `{"__typename":"CheckRun","name":"deploy","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://app.example/1"}`
		oldBad = `{"__typename":"StatusContext","context":"old","state":"ERROR"}`
		bad    = `{"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/me/tiro/actions/runs/12/job/34"}`
	)
	for name, tc := range map[string]struct {
		state, mergeable, checks string
		want                     output.State
		checked                  bool
		problem                  string
	}{
		"green":              {"OPEN", "MERGEABLE", good + "," + skip, output.Good, true, ""},
		"no checks":          {"OPEN", "MERGEABLE", "", output.Good, false, ""},
		"one runs":           {"OPEN", "MERGEABLE", good + "," + runs, output.Pending, true, ""},
		"an old one runs":    {"OPEN", "MERGEABLE", queued, output.Pending, true, ""},
		"not known yet":      {"OPEN", "UNKNOWN", good, output.Pending, true, ""},
		"red":                {"OPEN", "MERGEABLE", good + "," + bad, output.Broken, true, "lint https://github.com/me/tiro/actions/runs/12/job/34\n\n it is broken here"},
		"an old one is red":  {"OPEN", "UNKNOWN", oldBad, output.Broken, true, "old \n\nwrite readers"},
		"an app is red":      {"OPEN", "MERGEABLE", app, output.Broken, true, "deploy https://app.example/1\n\nit did not build"},
		"red while one runs": {"OPEN", "MERGEABLE", bad + "," + runs, output.Broken, true, "lint"},
		"a conflict":         {"OPEN", "CONFLICTING", good, output.Broken, true, "conflicts"},
		"merged":             {"MERGED", "UNKNOWN", bad, output.Accepted, false, ""},
		"closed":             {"CLOSED", "UNKNOWN", "", output.TurnedDown, false, ""},
	} {
		g, _ := fake(t, map[string]string{
			"pr-view": `{"state":"` + tc.state + `","headRefOid":"abc","mergeable":"` + tc.mergeable + `","statusCheckRollup":[` + tc.checks + `]}`,
			"api-repos_me_tiro_commits_abc_status?per_page=100":     `{"statuses":[{"context":"old","description":"write readers"}]}`,
			"api-repos_me_tiro_commits_abc_check-runs?per_page=100": `{"check_runs":[{"name":"deploy","output":{"title":"it did not build","summary":null}}]}`,
			"run-view": strings.Repeat("noise ", maxLog) + "it is broken here",
		})
		s, err := g.Status(t.Context(), "https://github.com/me/tiro/pull/1")
		if err != nil || s.State != tc.want || s.Checked != tc.checked || s.Version != "abc" || (s.Problem == "") != (tc.problem == "") {
			t.Errorf("%s: got %+v, %v; want %s", name, s, err, tc.want)
		}
		if len(s.Problem) > maxLog+500 {
			t.Errorf("%s: the log is not cut", name)
		}
		if tc.problem != "" && !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(s.Problem, "…", ""), " noise", ""), tc.problem) {
			t.Errorf("%s: the problem is %q", name, s.Problem)
		}
	}
}

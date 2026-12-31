// Command boxes tries a sandbox tool in every situation and says what held.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/boxed"
	"github.com/jonaswahringer/delta-flume/src/demo/suite"
)

type result struct {
	Group, Name, Note, Problem string
	Seconds                    float64
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "work" { // a run of a node's agent
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		if err := boxed.Work(ctx, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	tool := flag.String("tool", "apple", "apple, microsandbox, …")
	only := flag.String("only", "", "groups to try, with commas")
	image := flag.String("image", "agent-base:1", "")
	memory := flag.Int("memory", 2048, "in MB")
	cpus := flag.Int("cpus", 2, "")
	many := flag.Int("many", 3, "sandboxes at once")
	out := flag.String("json", "", "a file for the results")
	project := flag.String("project", "", "a clone of a project, for the group project")
	steps := flag.String("steps", "", "a folder with what the agent does there, see suite.Project")
	limit := flag.Duration("limit", 170*time.Second, "for one of the long groups")
	pick := flag.String("case", "", "only cases with this in their name")
	flag.Parse()
	t := box.Tools[*tool]
	if t == nil {
		fmt.Fprintln(os.Stderr, "no such tool")
		os.Exit(2)
	}
	spec := box.Spec{Image: *image, CPUs: *cpus, MemoryMB: *memory}
	name := fmt.Sprintf("demo-%s-%d", *tool, os.Getpid())
	mine := func(sandbox string) bool { return sandbox == name || strings.HasPrefix(sandbox, name+"-") }
	wants := func(group string) bool { return *only == "" || strings.Contains(","+*only+",", ","+group+",") }
	// Being stopped must not leave a sandbox behind.
	whole, stopped := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stopped()
	defer context.AfterFunc(whole, func() {
		left, _ := t.List(context.Background())
		for _, l := range left {
			if mine(l) {
				t.Remove(context.Background(), l)
			}
		}
		fmt.Println("FAIL stopped from outside")
		os.Exit(1)
	})()
	var results []result
	try := func(group, name string, limit time.Duration, do func(context.Context) (string, error)) {
		if !wants(group) || !strings.Contains(name, *pick) {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		start := time.Now()
		note, err := do(ctx)
		r := result{Group: group, Name: name, Note: note, Seconds: time.Since(start).Seconds()}
		mark := "ok  "
		if err != nil {
			r.Problem, mark = err.Error(), "FAIL"
			note = err.Error()
		}
		results = append(results, r)
		fmt.Printf("%s %5.1fs %-7s %-62s %s\n", mark, r.Seconds, group, name, note)
	}
	try("time", "an empty sandbox", 60*time.Second, func(ctx context.Context) (string, error) { return suite.Measure(ctx, t, name+"-m", spec) })
	need := false
	for _, group := range []string{"basics", "walls", "work", "agent", "codex", "limits", "speed", "soak"} {
		need = need || wants(group)
	}
	if need {
		start := time.Now()
		w, stop, err := suite.Start(context.Background(), t, name, spec)
		if err != nil {
			fmt.Println("FAIL cannot start:", err)
			os.Exit(1)
		}
		fmt.Printf("ok   %5.1fs open, with its door\n", time.Since(start).Seconds())
		for _, cases := range [][]suite.Case{suite.Simple, suite.Tools, suite.Agent, suite.Codex, suite.Limits, suite.Speed} {
			for _, c := range cases {
				try(c.Group, c.Name, c.Limit, func(ctx context.Context) (string, error) { return c.Try(ctx, w) })
			}
		}
		stop()
	}
	try("many", "several sandboxes at once", 170*time.Second, func(ctx context.Context) (string, error) { return suite.Many(ctx, t, name, spec, *many) })
	try("research", "every website can be read, and nothing at home", 100*time.Second, func(ctx context.Context) (string, error) { return suite.Research(ctx, t, name+"-r", spec) })
	if own := os.Getenv("OWN"); own != "" {
		try("own", "a real project is built and tested", 280*time.Second, func(ctx context.Context) (string, error) { return suite.Own(ctx, t, name+"-o", spec, own) })
	}
	// told gathers what a long case says on its way.
	told := func(do func(self string, say func(string)) error) (string, error) {
		self, err := os.Executable()
		if err != nil {
			return "", err
		}
		var steps strings.Builder
		if err := do(self, func(step string) { steps.WriteString("\n         - " + step) }); err != nil {
			return "", fmt.Errorf("%s\n%w", steps.String(), err)
		}
		return steps.String(), nil
	}
	try("whole", "delta-flume's own node, with its agents in sandboxes", *limit, func(ctx context.Context) (string, error) {
		return told(func(self string, say func(string)) error { return suite.Whole(ctx, *tool, spec, self, say) })
	})
	if *project != "" {
		try("project", "a real project, from its clone to a pull request", *limit, func(ctx context.Context) (string, error) {
			return told(func(self string, say func(string)) error {
				return suite.Project(ctx, *tool, spec, self, *project, *steps, say)
			})
		})
	}
	if left, err := t.List(context.Background()); err == nil {
		for _, l := range left {
			if mine(l) {
				fmt.Println("FAIL left behind:", l)
			}
		}
	}
	if *out != "" {
		text, _ := json.MarshalIndent(results, "", "  ")
		os.WriteFile(*out, text, 0o600)
	}
	for _, r := range results {
		if r.Problem != "" {
			os.Exit(1)
		}
	}
}

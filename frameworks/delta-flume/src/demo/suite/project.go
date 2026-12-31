package suite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/demo/box"
	"github.com/jonaswahringer/delta-flume/src/demo/fake"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Project is the real node with one unit of a real project, up to its pull
// request. The node gets a copy, so nothing arrives in the project itself. What
// the agent does is in the folder steps, one file for each step, by name: a .sh
// is a command, and a .look is the path of a picture that it looks at. What it
// saw is left next to them.
func Project(ctx context.Context, tool string, spec box.Spec, self, project, steps string, say func(string)) error {
	project, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	key := unit.Key{Vessel: "maintenance", Project: "own", Instance: "trial", Subject: "one"}
	p, end, err := build(ctx, tool, spec, self, key, `git clone -q --bare --no-hardlinks "`+project+`" origin`, say)
	if err != nil {
		return err
	}
	defer end()
	files, err := os.ReadDir(steps)
	if err != nil {
		return err
	}
	var names []string
	for _, f := range files {
		text, err := os.ReadFile(filepath.Join(steps, f.Name()))
		if err != nil {
			return err
		}
		switch filepath.Ext(f.Name()) {
		case ".sh":
			p.model.Steps = append(p.model.Steps, fake.Bash(string(text)))
		case ".look":
			p.model.Steps = append(p.model.Steps, fake.Step{Tool: "Read", Input: map[string]any{"file_path": strings.TrimSpace(string(text))}})
		default:
			continue
		}
		names = append(names, f.Name())
	}
	p.work(1, "Do what the project needs.")
	word := make(chan error, 1)
	go func() {
		what, err := p.hears(ctx, 1)
		if err == nil && what != "done" {
			err = fail("%s", what)
		}
		word <- err
	}()
	for seen := 0; ; {
		var over bool
		select {
		case err = <-word:
			over = true
		case <-time.After(100 * time.Millisecond):
		}
		results, pictures := p.model.Results()
		for ; seen < len(results); seen++ {
			if seen < len(names) {
				p.step(names[seen] + ": " + short(results[seen]))
			}
		}
		if !over {
			continue
		}
		for i, picture := range pictures {
			os.WriteFile(filepath.Join(steps, "seen-"+string(rune('a'+i))+".png"), picture, 0o600)
		}
		if err != nil {
			return fail("%v\n%s", err, p.log())
		}
		break
	}
	if len(p.prs) != 1 {
		return fail("%d pull requests", len(p.prs))
	}
	change, err := p.sh(`git -C origin diff --stat HEAD ` + key.Branch(1))
	if err != nil {
		return err
	}
	p.step("on the branch: " + short(change))
	return nil
}

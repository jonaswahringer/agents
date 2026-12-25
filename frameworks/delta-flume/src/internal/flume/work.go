package flume

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// work describes running units to the node that has them.
func (f *Flume) work(ctx context.Context, units []unit.Unit) ([]api.Work, error) {
	projects, err := f.Projects.List(ctx)
	if err != nil {
		return nil, err
	}
	repos := map[string]string{}
	for _, p := range projects {
		repos[p.Name] = p.Repo
	}
	all := make([]api.Work, len(units))
	for i, u := range units {
		all[i] = api.Work{
			Key: u.Key, Run: u.Run, Repo: repos[u.Key.Project], Branch: u.Branch,
			Allowance: int(vessel.DefaultAllowance / time.Minute), Update: update(u),
		}
		// Someone can break or remove these files while an agent works. That
		// must not stop the agent, so the unit stays in the list.
		instance, err := f.Projects.Instance(ctx, u.Key)
		if err != nil {
			f.Log.Warn("cannot read the vessel instance of a running unit", "key", u.Key.String(), "error", err)
			continue
		}
		all[i].Allowance = int(instance.Allowance / time.Minute)
		// The rules stay the ones it was started with.
		rules, err := vessel.ReadType(f.Types, vessel.Ref{Type: u.Key.Vessel, Version: u.VesselVersion})
		if err != nil {
			f.Log.Warn("cannot read the vessel type of a running unit", "key", u.Key.String(), "error", err)
			continue
		}
		all[i].Task = task(u, rules, instance)
	}
	return all, nil
}

// task is what an agent that knows nothing of the unit is told.
func task(u unit.Unit, rules vessel.Type, instance vessel.Instance) string {
	parts := []string{
		fmt.Sprintf(`You work on one unit of a vessel, alone and without anyone watching. A vessel is one lasting responsibility in a project, and a unit is one piece of its work.

- Unit: %s
- Project: %s, checked out in the folder you are in
- Branch: %s, which is yours alone and is checked out already

Follow the project's own instructions, such as its AGENTS.md. Do what the unit asks and nothing beyond it.`, u.Key, u.Key.Project, u.Branch),
		section("The rules of this vessel", rules.Text),
		section("What this instance keeps", instance.Text),
	}
	if len(u.Outputs) > 0 {
		parts = append(parts, section("What was handed in for this unit before", outputs(u)))
	}
	return strings.Join(append(parts, section("The unit", message(u))), "\n\n")
}

// update is what the agent that had the unit before is told.
func update(u unit.Unit) string {
	return "You go on with the unit " + u.Key.String() + ".\n\n" + message(u)
}

func message(u unit.Unit) string {
	if u.Note == "" {
		return u.Message
	}
	return u.Message + "\n\nOn top of that:\n\n" + u.Note
}

func outputs(u unit.Unit) string {
	var lines []string
	for _, o := range u.Outputs {
		lines = append(lines, fmt.Sprintf("- %s: %s", o.Kind, o.URL))
	}
	return strings.Join(lines, "\n")
}

// section puts text under a heading. The text has headings of its own, so
// tags mark where it begins and ends.
func section(title, text string) string {
	return fmt.Sprintf("<section title=%q>\n%s\n</section>", title, strings.TrimSpace(text))
}

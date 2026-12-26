package flume

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// Vessels lists every vessel instance, grouped by type. It leaves out the ones
// it cannot read; the log says why.
func (f *Flume) Vessels(ctx context.Context) (all []api.Vessel, err error) {
	instances, err := f.Projects.Instances(ctx)
	if err != nil {
		if instances == nil {
			return nil, err
		}
		f.Log.Warn("cannot read every vessel instance", "error", err)
	}
	for _, i := range instances {
		at := slices.IndexFunc(all, func(v api.Vessel) bool { return v.Type == i.Vessel.String() })
		if at < 0 {
			rules, err := vessel.ReadType(f.Types, i.Vessel)
			if err != nil {
				f.Log.Warn("cannot read a vessel type", "error", err)
				continue
			}
			at = len(all)
			all = append(all, api.Vessel{Type: i.Vessel.String(), Outputs: slices.Sorted(maps.Keys(rules.Outputs)), Rules: rules.Text})
		}
		all[at].Instances = append(all[at].Instances, api.Instance{
			Path: i.Vessel.Type + "/" + i.Project + "/" + i.Name, Paused: i.Paused, Text: i.Text,
		})
	}
	return all, nil
}

// ErrRoute: work cannot go there.
var ErrRoute = errors.New("this route leads nowhere")

// checkRoute makes sure that a human is only shown a route that works.
func (f *Flume) checkRoute(ctx context.Context, to unit.Route) error {
	work := unit.Submission{Key: to.Key, Message: to.Message, Priority: to.Priority, TriggerName: "triage"}
	if err := work.Check(); err != nil {
		return fmt.Errorf("%w: %w", ErrRoute, err)
	}
	if hides(to.Message) || hides(to.Key.Subject) {
		return fmt.Errorf("%w: the message or the key has characters that a human cannot see; write it in plain text", ErrRoute)
	}
	// It is one of those that the agent was shown, so there is nothing to fetch.
	i, err := f.Projects.Instance(ctx, to.Key)
	if err != nil {
		return err
	}
	rules, err := vessel.ReadType(f.Types, i.Vessel)
	if err != nil {
		return err
	}
	if _, routes := rules.Outputs[output.Route]; routes {
		return fmt.Errorf("%w: %s only sends work on to others", ErrRoute, to.Key.Vessel)
	}
	return nil
}

// hides reports whether a text says more to an agent than to the human who
// reads it before.
func hides(text string) bool {
	joined := true
	for _, r := range text {
		// These join the letters of some languages, and the parts of emoji.
		// Several in a row, or one at the start, join nothing.
		if r == '\u200C' || r == '\u200D' {
			if joined {
				return true
			}
			joined = true
			continue
		}
		joined = false
		// These print nothing, whatever unicode.IsPrint says. U+FE0F is left
		// out, because it is in many emoji and says nothing.
		blank := unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) && r != '\uFE0F' || r == '\u2800'
		if blank || !unicode.IsPrint(r) && r != '\n' && r != '\t' {
			return true
		}
	}
	return false
}

// proposed reports whether an agent of the unit can have made proposals before.
func proposed(u unit.Unit, rules vessel.Type) bool {
	_, routes := rules.Outputs[output.Route]
	return routes && u.Run > 1
}

// became tells an agent that goes on what a human made of its proposals.
func became(u unit.Unit) string {
	var lines []string
	for _, o := range u.Outputs {
		if o.Kind == output.Route {
			lines = append(lines, fmt.Sprintf("- %s, %s: %s", strings.ReplaceAll(string(o.Decision), "_", " "), o.Route.Key, o.Route.Message))
		}
	}
	text := "Of your proposals so far, none has been decided on, and they are all gone."
	if lines != nil {
		text = "A human has decided on these proposals:\n\n" + strings.Join(lines, "\n") + "\n\nDo not propose them again. Any others you have made are gone."
	}
	return text + " Propose again what should still stand."
}

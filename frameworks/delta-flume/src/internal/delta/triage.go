package delta

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Trigger is the name of what hands in work that a human has let through.
const Trigger = "triage"

// Triage finds a vessel for an idea that has none yet. Its agent is a vessel as
// well, and only proposes: a human decides where the idea goes.
type Triage struct {
	Intake  *Intake
	Vessels interface {
		Vessels(ctx context.Context) ([]api.Vessel, error)
	}
}

// Desks are the vessel instances that take ideas, by their paths. Most people
// need one.
func (t *Triage) Desks(ctx context.Context) (paths []string, err error) {
	all, err := t.Vessels.Vessels(ctx)
	for _, v := range all {
		if !slices.Contains(v.Outputs, output.Route) {
			continue
		}
		for _, i := range v.Instances {
			if !i.Paused {
				paths = append(paths, i.Path)
			}
		}
	}
	return paths, err
}

// Idea gives an idea to a desk. The same words again are the same idea.
func (t *Triage) Idea(ctx context.Context, desk, text, by string) (key unit.Key, receipt api.Receipt, err error) {
	if desks, err := t.Desks(ctx); err != nil {
		return key, receipt, err
	} else if !slices.Contains(desks, desk) {
		return key, receipt, fmt.Errorf("%w: %q takes no ideas", ErrInvalid, desk)
	}
	if err := key.UnmarshalText([]byte(desk + "/" + subject(text))); err != nil {
		return key, receipt, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	receipt, err = t.Intake.Take(ctx, unit.Submission{Key: key, Message: text, Priority: unit.Normal, TriggerName: "idea", TriggeredBy: by})
	return key, receipt, err
}

// subject names an idea by its first words, and by a mark of all of them.
func subject(text string) string {
	const most = 40
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var name string
	for _, word := range words {
		if len(name)+len(word) > most {
			break
		}
		name += word + "-"
	}
	return fmt.Sprintf("%s%x", name, sha256.Sum256([]byte(text)))[:len(name)+4]
}

// Routes is the flume.Service for the proposals of triage.
type Routes struct{ Intake *Intake }

// Accept hands the work in. Doing it twice does nothing more.
func (r *Routes) Accept(ctx context.Context, o unit.Output) error {
	_, err := r.Intake.Take(ctx, unit.Submission{
		Key: o.Route.Key, Message: o.Route.Message, Priority: o.Route.Priority, TriggerName: Trigger, TriggeredBy: "delta-flume", Stands: true,
	})
	return err
}

// TurnDown has nothing to undo.
func (*Routes) TurnDown(context.Context, unit.Output) error { return nil }

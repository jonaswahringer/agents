package flume

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/output"
	"github.com/jonaswahringer/delta-flume/src/internal/project"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
	"github.com/jonaswahringer/delta-flume/src/internal/vessel"
)

// handsOn is a service that nobody has to watch.
type handsOn struct{ accepted []unit.Route }

func (h *handsOn) Accept(_ context.Context, o unit.Output) error {
	h.accepted = append(h.accepted, o.Route)
	return nil
}
func (h *handsOn) TurnDown(context.Context, unit.Output) error { return nil }

func TestRoutes(t *testing.T) {
	w, s := newWorld(t), new(handsOn)
	w.Services = map[string]Service{output.Route: s}
	w.instances["ideas"] = vessel.Instance{Vessel: vessel.Ref{Type: "triage", Version: 1}, Allowance: time.Hour}
	idea := unit.Key{Vessel: "triage", Project: "tiro", Instance: "ideas", Subject: "faster"}
	now := func() unit.Unit {
		t.Helper()
		u, err := w.db.Unit(t.Context(), idea)
		if err != nil {
			t.Fatal(err)
		}
		return *u
	}
	propose := func(to unit.Route) error {
		u := now()
		return w.HandIn(t.Context(), "mac", api.HandedIn{Run: api.Run{Key: idea, Run: u.Run}, Kind: output.Route, Route: to})
	}
	start := func() api.Work {
		t.Helper()
		plan, err := w.Sync(t.Context(), "mac", api.Report{Capacity: 1})
		if err != nil || len(plan.Work) != 1 {
			t.Fatalf("got %+v, %v", plan, err)
		}
		return plan.Work[0]
	}
	finish := func() {
		t.Helper()
		u := now()
		if err := w.Done(t.Context(), "mac", api.Run{Key: idea, Run: u.Run}); err != nil {
			t.Fatal(err)
		}
	}
	w.submit(idea, unit.Normal)
	start()
	good := unit.Route{Key: key("dependencies", "lodash"), Message: "Update it:\n\t„schnell“ 👩‍💻 ✔️", Priority: unit.Low}
	for why, want := range map[string]struct {
		change func(*unit.Route)
		err    error
	}{
		"no such instance":     {func(r *unit.Route) { r.Key.Instance = "docs" }, project.ErrUnknown},
		"only sends it on":     {func(r *unit.Route) { r.Key = idea }, ErrRoute},
		"a hidden message":     {func(r *unit.Route) { r.Message = "fix a typo\U000E0041\U000E0042" }, ErrRoute},
		"a hidden subject":     {func(r *unit.Route) { r.Key.Subject = "typo\U000E0101" }, ErrRoute},
		"a Mongolian selector": {func(r *unit.Route) { r.Message = "fix\u180B\u180C a typo" }, ErrRoute},
		"a hidden joiner":      {func(r *unit.Route) { r.Message = "fix\u034F a typo" }, ErrRoute},
		"a hidden code":        {func(r *unit.Route) { r.Message = "fix\u200D\u200C\u200D a typo" }, ErrRoute},
		"turned around":        {func(r *unit.Route) { r.Message = "fix \u202Ea typo" }, ErrRoute},
		"no message":           {func(r *unit.Route) { r.Message = " " }, ErrRoute},
		"no priority":          {func(r *unit.Route) { r.Priority = 0 }, ErrRoute},
		"not a subject at all": {func(r *unit.Route) { r.Key.Subject = "a b" }, ErrRoute},
	} {
		to := good
		want.change(&to)
		if err := propose(to); !errors.Is(err, want.err) {
			t.Errorf("%s: got %v, want %v", why, err, want.err)
		}
	}
	other := unit.Route{Key: key("app", "crash"), Message: "find out why", Priority: unit.High}
	if err := errors.Join(propose(good), propose(other)); err != nil {
		t.Fatal(err)
	}
	finish()
	u := now()
	if !u.NeedsHuman() || len(u.Outputs) != 2 {
		t.Fatalf("the unit is %+v", u)
	}

	// One is accepted, and for the rest a human wants something else.
	if err := w.Accept(t.Context(), Seen{Key: idea, Run: u.Run, URL: u.Outputs[0].URL}, "iphone"); err != nil {
		t.Fatal(err)
	}
	if len(s.accepted) != 1 || s.accepted[0] != good {
		t.Errorf("accepted: %+v", s.accepted)
	}
	if err := w.Revise(t.Context(), Seen{Key: idea, Run: u.Run}, "the app needs no work", "iphone"); err != nil {
		t.Fatal(err)
	}
	// One that has its session still, and one that has lost it.
	for _, told := range []string{start().Update, start().Task} {
		if !strings.Contains(told, "- accepted, maintenance/tiro/dependencies/lodash: Update it") || strings.Contains(told, "crash") || !strings.Contains(told, "Any others you have made are gone") {
			t.Errorf("the agent does not know what became of its proposals: %s", told)
		}
	}
	finish()
	if u := now(); u.Status != unit.Landed || len(u.Outputs) != 1 {
		t.Errorf("the old proposal is still there: %+v", u)
	}
}

func TestVessels(t *testing.T) {
	w := newWorld(t)
	w.instances["new"] = vessel.Instance{Vessel: vessel.Ref{Type: "unheard", Version: 9}}
	w.instances["zebra"] = vessel.Instance{Vessel: vessel.Ref{Type: "triage", Version: 1}, Paused: true}
	all, err := w.Vessels(t.Context())
	if err != nil || len(all) != 2 {
		t.Fatalf("got %+v, %v", all, err)
	}
	if v := all[0]; v.Type != "maintenance@1" || v.Rules != "the rules\n" || len(v.Instances) != 2 || v.Instances[1].Path != "maintenance/tiro/dependencies" || v.Instances[1].Text != "keep packages new" {
		t.Errorf("got %+v", v)
	}
	if v := all[1]; v.Outputs[0] != output.Route || !v.Instances[0].Paused {
		t.Errorf("got %+v", v)
	}
}

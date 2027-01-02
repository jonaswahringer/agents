package steps

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// at is a run whose agent has handed in a commit, and how it went on: a letter
// for each step that is over. w, v, r and h passed, and V, R and H found what
// the next word says.
func at(t *testing.T, how string) *Progress {
	t.Helper()
	p := new(Progress)
	p.Start(1, "told")
	steps := map[byte]Step{'w': Write, 'v': Verify, 'r': Review, 'h': HandIn}
	for i, word := range strings.Fields(how) {
		name, found, _ := strings.Cut(word, ":")
		lower := strings.ToLower(name)
		if p.Next != steps[lower[0]] {
			t.Fatalf("%q: at %d the next step is %s", how, i, p.Next)
		}
		switch {
		case name == "w":
			if found != "same" {
				p.HoldChange(Change{Commit: fmt.Sprint(i)})
			}
			p.Wrote()
		case name == lower:
			p.Passed(nil)
		default:
			p.Failed([]string{found})
		}
	}
	return p
}

func TestTheOrder(t *testing.T) {
	for how, want := range map[string]struct {
		next  Step
		round int
	}{
		"":                              {Write, 1},
		"w":                             {Verify, 1},
		"w v":                           {Review, 1},
		"w v r":                         {HandIn, 1},
		"w v r h":                       {Done, 1},
		"w V:x":                         {Write, 2},
		"w v R:x":                       {Write, 2},
		"w v r H:x":                     {Write, 2},
		"w V:x w v R:x w v r h":         {Done, 3},
		"w V:x w V:y w V:x":             {Write, 4}, // each time something else
		"w V:1s w V:25s":                {Ask, 2},   // only the time has changed
		"w v R:x w v R:x":               {Ask, 2},
		"w v R:x w:same":                {Ask, 2},
		"w v r H:x w:same":              {Ask, 2},
		"w V:x w:same":                  {Verify, 2}, // such as a file that only had to go
		"w V:a w V:b w V:c w V:d":       {Write, 5},
		"w V:a w V:b w V:c w V:d w V:e": {Ask, 5},
	} {
		if p := at(t, how); p.Next != want.next || p.Round != want.round {
			t.Errorf("%q: got %s in round %d, want %s in round %d", how, p.Next, p.Round, want.next, want.round)
		}
	}
	nothing := new(Progress)
	nothing.Start(1, "")
	if nothing.Wrote(); nothing.Next != Done {
		t.Errorf("nothing was handed in: %s", nothing.Next)
	}
	if p := at(t, "w v R:bad w v R:bad"); !strings.Contains(p.Question, "The review") || !strings.Contains(p.Question, "- bad") {
		t.Errorf("a human is asked %q", p.Question)
	}
}

func TestStart(t *testing.T) {
	for _, tc := range []struct {
		name, how string
		run       int
		told      string
		next      Step
		round     int
		found     int
	}{
		{"the node was restarted", "w V:x w", 1, "told", Verify, 2, 1},
		{"and the server words it differently now", "w V:x w", 1, "else", Verify, 2, 1},
		{"a human tries again", "w V:x w v", 2, "told", Review, 2, 1},
		{"a human tries again with a note", "w V:x", 2, "else", Write, 1, 1},
		{"and what was found is repaired", "w V:x w v", 2, "else", Write, 1, 0},
		{"a human has answered", "w v R:x w:same", 2, "else", Write, 1, 1},
		{"a human has answered nothing new", "w v R:x w:same", 2, "told", Write, 1, 1},
		{"it comes back after the end", "w v R:x w v r h", 2, "else", Write, 1, 0},
		{"it comes back the same", "w v r h", 2, "told", Write, 1, 0},
		{"the run is over, and the server has not heard", "w v r h", 1, "told", Done, 1, 0},
	} {
		p := at(t, tc.how)
		held := p.Held
		p.Start(tc.run, tc.told)
		if p.Next != tc.next || p.Round != tc.round || len(p.Found) != tc.found || p.Run != tc.run || !reflect.DeepEqual(p.Held, held) {
			t.Errorf("%s: got %+v", tc.name, p)
		}
	}
	// A human has had a say, so the same work may go to the review again.
	p := at(t, "w v R:x w:same")
	p.Start(2, "it is right as it is")
	if p.Wrote(); p.Next != Verify {
		t.Errorf("the next step is %s", p.Next)
	}
}

func TestSaving(t *testing.T) {
	file := filepath.Join(t.TempDir(), "steps.json")
	if p, err := Load(file); err != nil || p.Next != "" {
		t.Errorf("without a file: %+v, %v", p, err)
	}
	p := at(t, "w v R:x w")
	p.HoldReport(Report{Name: "a", URL: "1"})
	before := *p
	p.HoldReport(Report{Name: "a", URL: "2"})
	if len(p.Held.Reports) != 1 || before.Held.Reports[0].URL != "1" {
		t.Errorf("held %v, and before that %v", p.Held.Reports, before.Held.Reports)
	}
	for _, one := range []Progress{before, *p} {
		if err := one.Save(file); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(file); err != nil || !reflect.DeepEqual(got, one) {
			t.Errorf("got %+v, %v, want %+v", got, err, one)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*")); len(left) != 1 {
		t.Errorf("left are %v", left)
	}
}

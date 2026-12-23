package unit

import (
	"slices"
	"testing"
	"time"
)

func TestSortQueue(t *testing.T) {
	const day = 24 * time.Hour
	queued := func(name string, p Priority, waited time.Duration) Unit {
		return Unit{
			Submission: Submission{Key: Key{Subject: name}, Priority: p},
			QueuedAt:   at.Add(-waited),
		}
	}
	units := []Unit{
		queued("low, 1 year", Low, 365*day),
		queued("normal, new", Normal, 0),
		queued("low, 13 days", Low, 13*day),
		queued("high, new", High, 0),
		queued("low, 15 days", Low, 15*day),
		queued("critical, new", Critical, 0),
		queued("high, 1 day", High, day),
		queued("normal, 15 days", Normal, 15*day),
	}
	for _, tc := range []struct {
		name  string
		every time.Duration
		want  []string
	}{
		{"a step every two weeks", RaiseEvery, []string{
			"critical, new",
			"low, 1 year", "normal, 15 days", "high, 1 day", "high, new",
			"low, 15 days", "normal, new",
			"low, 13 days",
		}},
		{"raising is off", 0, []string{
			"critical, new",
			"high, 1 day", "high, new",
			"normal, 15 days", "normal, new",
			"low, 1 year", "low, 15 days", "low, 13 days",
		}},
	} {
		sorted := slices.Clone(units)
		SortQueue(sorted, at, tc.every)
		var got []string
		for _, u := range sorted {
			got = append(got, u.Key.Subject)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
	}
	if units[0].Priority != Low {
		t.Error("sorting must not change the stored priority")
	}
}

func TestParsePriority(t *testing.T) {
	for _, name := range []string{"low", "normal", "high", "critical"} {
		if p, err := ParsePriority(name); err != nil || p.String() != name {
			t.Errorf("ParsePriority(%q) = %v, %v", name, p, err)
		}
	}
	for _, name := range []string{"", "none", "High"} {
		if p, err := ParsePriority(name); err == nil {
			t.Errorf("ParsePriority(%q) = %v, want an error", name, p)
		}
	}
}

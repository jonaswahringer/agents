package vessel

import (
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	const layout = "2006-01-02 15:04"
	for _, tc := range []struct{ schedule, now, last string }{
		{"every day at 05:00", "2026-12-25 05:00", "2026-12-25 05:00"},
		{"every day at 05:00", "2026-12-25 04:59", "2026-12-24 05:00"},
		{"every day at 05:00", "2027-01-01 04:00", "2026-12-31 05:00"},
		{"every friday at 05:00", "2026-12-25 06:00", "2026-12-25 05:00"}, // a Friday
		{"every friday at 05:00", "2026-12-25 04:00", "2026-12-18 05:00"},
		{"every saturday at 23:30", "2026-12-25 04:00", "2026-12-19 23:30"},
		{"every sunday at 05:00", "2026-03-29 12:00", "2026-03-29 05:00"}, // the clocks went forward
		{"every sunday at 05:00", "2026-10-31 12:00", "2026-10-25 05:00"}, // and back
		{"every month at 00:15", "2026-12-01 00:15", "2026-12-01 00:15"},
		{"every month at 00:15", "2027-01-01 00:14", "2026-12-01 00:15"},
	} {
		s, err := ParseSchedule(tc.schedule)
		if err != nil || s.String() != tc.schedule {
			t.Errorf("%s: read as %q, %v", tc.schedule, s, err)
		}
		now, err := time.ParseInLocation(layout, tc.now, vienna)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Last(now).Format(layout); got != tc.last {
			t.Errorf("%s at %s: last at %s, want %s", tc.schedule, tc.now, got, tc.last)
		}
	}
	if s, err := ParseSchedule("Every Monday at 5:00"); err != nil || s.String() != "every monday at 05:00" {
		t.Errorf("got %q, %v", s, err)
	}
	for _, wrong := range []string{"", "every day", "every day at 25:00", "every sunday 05:00", "every sun at 05:00", "every 4 weeks at 05:00", "every day at 05:00 UTC"} {
		if s, err := ParseSchedule(wrong); err == nil || s != (Schedule{}) {
			t.Errorf("%q: got %+v, %v", wrong, s, err)
		}
	}
	if never := (Schedule{}); !never.Last(time.Now()).IsZero() || never.String() != "" {
		t.Error("the zero schedule must be never")
	}
}

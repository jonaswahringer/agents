package vessel

import (
	"fmt"
	"strings"
	"time"
)

// Schedule is when an instance's agent goes on its round, in the server's local
// time. The zero Schedule is never.
type Schedule struct {
	often        often
	weekday      time.Weekday // when it is weekly
	hour, minute int
}

type often int

const (
	never often = iota
	daily
	weekly
	monthly // on the first day
)

// ParseSchedule reads a schedule such as "every sunday at 05:00".
func ParseSchedule(text string) (s Schedule, err error) {
	wrong := fmt.Errorf(`schedule %q: want "every day at 05:00", "every sunday at 05:00" or "every month at 05:00"`, text)
	words := strings.Fields(strings.ToLower(text))
	if len(words) != 4 || words[0] != "every" || words[2] != "at" {
		return s, wrong
	}
	at, err := time.Parse("15:04", words[3])
	if err != nil {
		return s, wrong
	}
	s.hour, s.minute = at.Hour(), at.Minute()
	switch words[1] {
	case "day":
		s.often = daily
		return s, nil
	case "month":
		s.often = monthly
		return s, nil
	}
	for day := time.Sunday; day <= time.Saturday; day++ {
		if words[1] == strings.ToLower(day.String()) {
			s.often, s.weekday = weekly, day
			return s, nil
		}
	}
	return Schedule{}, wrong
}

// String is the schedule as ParseSchedule reads it, or empty for never.
func (s Schedule) String() string {
	on := map[often]string{daily: "day", weekly: strings.ToLower(s.weekday.String()), monthly: "month"}[s.often]
	if on == "" {
		return ""
	}
	return fmt.Sprintf("every %s at %02d:%02d", on, s.hour, s.minute)
}

// Last is the newest time of the schedule that is not after now. It is zero for
// a schedule that is never.
func (s Schedule) Last(now time.Time) time.Time {
	at := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, s.hour, s.minute, 0, 0, now.Location())
	}
	year, month, day := now.Date()
	switch s.often {
	case daily:
		if last := at(year, month, day); !last.After(now) {
			return last
		}
		return at(year, month, day-1)
	case weekly:
		day -= int(now.Weekday()-s.weekday+7) % 7
		if last := at(year, month, day); !last.After(now) {
			return last
		}
		return at(year, month, day-7)
	case monthly:
		if last := at(year, month, 1); !last.After(now) {
			return last
		}
		return at(year, month-1, 1)
	}
	return time.Time{}
}

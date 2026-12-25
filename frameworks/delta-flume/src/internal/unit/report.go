package unit

import (
	"crypto/sha256"
	"fmt"
	"time"
)

// Report is an output that the user should read, and does not have to decide
// on. It outlives its unit, which can start from nothing again before they have
// read it.
type Report struct {
	ID      string
	Key     Key
	Message string // the one that its agent got
	URL     string
	At      time.Time
	// ReadAt is zero until the user has opened it.
	ReadAt time.Time
}

// NewReports are the ones that a step from before to after brings. A unit that
// lands because the user accepted something brings none, because they were
// before them then.
func NewReports(before, after Unit) (reports []Report) {
	if before.Status != Running || after.Status != Landed {
		return nil
	}
	for _, o := range after.With(NotNeeded) {
		id := sha256.Sum256(fmt.Appendf(nil, "%s %d %s", after.Key, after.Run, o.URL))
		reports = append(reports, Report{ID: fmt.Sprintf("%x", id[:16]), Key: after.Key, Message: after.Given, URL: o.URL, At: after.UpdatedAt})
	}
	return reports
}

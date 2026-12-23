package unit

import (
	"fmt"
	"slices"
	"time"
)

// The methods here are the arrows of the unit's statechart, and the only way
// a unit changes its status. Each one refuses a unit that is not in the
// status its arrow starts from, and then changes nothing.

// New is the unit for the first message of a key.
func New(s Submission, now time.Time) Unit {
	u := Unit{Submission: s, Unread: true}
	u.enqueue(now)
	return u
}

// Receive takes another submission for the unit's key. It reports false and
// changes nothing when the message is the one the unit already has. While an
// agent runs, a new message waits until the run ends.
func (u *Unit) Receive(s Submission, now time.Time) (bool, error) {
	if s.Key != u.Key {
		return false, fmt.Errorf("%s: got a submission for %s", u.Key, s.Key)
	}
	if s.Message == u.Message {
		return false, nil
	}
	u.Submission, u.Unread, u.UpdatedAt = s, true, now
	// A unit that already waits keeps its place.
	if u.Status != Running && u.Status != Queued {
		u.enqueue(now)
	}
	return true, nil
}

// Start: a node started the unit's agent.
func (u *Unit) Start(node string, vesselVersion int, now time.Time) error {
	if err := u.must("start", Queued); err != nil {
		return err
	}
	u.RoutedTo, u.VesselVersion = node, vesselVersion
	u.Unread, u.StartedAt = false, now
	u.set(Running, now)
	return nil
}

// Fail: its agent would not start, went silent, or went over its limit.
func (u *Unit) Fail(now time.Time) error {
	if err := u.must("fail", Queued, Running); err != nil {
		return err
	}
	if u.Status == Queued {
		u.set(Failed, now)
		return nil
	}
	u.endRun(Failed, now)
	return nil
}

// OpenPR: the agent finished, and its pull request at url is open. A later
// run updates the same pull request.
func (u *Unit) OpenPR(url string, now time.Time) error {
	if err := u.must("open a pull request", Running); err != nil {
		return err
	}
	if url == "" {
		return fmt.Errorf("%s: the pull request has no URL", u.Key)
	}
	if pr := u.openPR(); pr >= 0 && u.Links[pr].URL != url {
		return fmt.Errorf("%s: %s is still open, so %s cannot be a second one", u.Key, u.Links[pr].URL, url)
	}
	same := func(l Link) bool { return l.Kind == PullRequest && l.URL == url }
	if i := slices.IndexFunc(u.Links, same); i >= 0 {
		u.setPR(i, PROpen)
	} else {
		u.Links = append(slices.Clone(u.Links), Link{Kind: PullRequest, URL: url, PR: PROpen})
	}
	u.endRun(InReview, now)
	return nil
}

// Ask: the agent stopped because it needs an answer from a human.
func (u *Unit) Ask(now time.Time) error {
	if err := u.must("ask", Running); err != nil {
		return err
	}
	u.endRun(InputRequired, now)
	return nil
}

// Answer: a human answered, and the same agent goes on.
func (u *Unit) Answer(now time.Time) error {
	if err := u.must("answer", InputRequired); err != nil {
		return err
	}
	u.StartedAt = now
	u.set(Running, now)
	return nil
}

// Done: the agent found nothing to do. A pull request from an earlier run
// still waits for its human.
func (u *Unit) Done(now time.Time) error {
	if err := u.must("end", Running); err != nil {
		return err
	}
	if u.openPR() >= 0 {
		u.endRun(InReview, now)
	} else {
		u.endRun(Closed, now)
	}
	return nil
}

// Retry: a human wants the same message tried again.
func (u *Unit) Retry(now time.Time) error {
	if err := u.must("retry", Failed); err != nil {
		return err
	}
	u.enqueue(now)
	return nil
}

// Merge: a human merged the open pull request.
func (u *Unit) Merge(now time.Time) error { return u.decide(PRMerged, Landed, now) }

// ClosePR: a human closed the open pull request without merging it.
func (u *Unit) ClosePR(now time.Time) error { return u.decide(PRClosed, Closed, now) }

// decide records what became of the open pull request. Only a unit in review
// ends with it: a queued, running, asking or failed one has more to do.
func (u *Unit) decide(pr PRState, end Status, now time.Time) error {
	i := u.openPR()
	if i < 0 {
		return fmt.Errorf("%s: there is no open pull request", u.Key)
	}
	u.setPR(i, pr)
	u.UpdatedAt = now
	if u.Status == InReview {
		u.set(end, now)
	}
	return nil
}

// endRun ends the agent's run. A message that arrived meanwhile queues the
// unit again, however the run ended.
func (u *Unit) endRun(next Status, now time.Time) {
	if u.Unread {
		u.enqueue(now)
		return
	}
	u.set(next, now)
}

func (u *Unit) enqueue(now time.Time) {
	u.QueuedAt = now
	u.set(Queued, now)
}

func (u *Unit) set(s Status, now time.Time) { u.Status, u.UpdatedAt = s, now }

// openPR is the index of the open pull request in Links, or -1.
func (u *Unit) openPR() int {
	return slices.IndexFunc(u.Links, func(l Link) bool { return l.Kind == PullRequest && l.PR == PROpen })
}

// setPR changes a copy of Links, so a copy of the unit never changes with it.
func (u *Unit) setPR(i int, pr PRState) {
	u.Links = slices.Clone(u.Links)
	u.Links[i].PR = pr
}

func (u *Unit) must(do string, from ...Status) error {
	if !slices.Contains(from, u.Status) {
		return fmt.Errorf("%s: cannot %s a unit that is %s", u.Key, do, u.Status)
	}
	return nil
}

package unit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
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

// also is between two messages that both count.
const also = "\n\nAnd also:\n\n"

// Receive takes another submission for the unit's key. It reports false and
// changes nothing when the unit already has the message. A new message replaces
// one that no agent has read, but not one that Stands: that one counts until the
// unit is over. While an agent runs, a new message waits until the run ends.
func (u *Unit) Receive(s Submission, now time.Time) (bool, error) {
	if s.Key != u.Key {
		return false, fmt.Errorf("%s: got a submission for %s", u.Key, s.Key)
	}
	if s.Message == u.Message || slices.Contains(strings.Split(u.Message, also), s.Message) {
		return false, nil
	}
	over := u.Status == Landed || u.Status == Closed
	if u.Stands && !over || s.Stands && u.Unread {
		s.Message, s.Stands, s.Priority = u.Message+also+s.Message, true, max(s.Priority, u.Priority)
	}
	u.Submission, u.Unread, u.Returned, u.UpdatedAt = s, true, 0, now
	switch u.Status {
	case Queued, Running: // a unit that already waits keeps its place
	case Landed, Closed:
		u.Outputs, u.Branch, u.RoutedTo = nil, "", "" // it starts from nothing
		u.enqueue(now)
	default:
		u.enqueue(now)
	}
	return true, nil
}

// Start: a node started the unit's agent. Routes that wait are gone then.
func (u *Unit) Start(node string, terms Terms, now time.Time) error {
	if err := u.must("start", Queued); err != nil {
		return err
	}
	u.RoutedTo, u.Terms, u.Given = node, terms, u.Message
	u.Run++
	if u.Branch == "" {
		u.Branch = u.Key.Branch(u.Run)
	}
	// The agent has another look, and proposes again what still stands.
	u.Outputs = slices.DeleteFunc(slices.Clone(u.Outputs), func(o Output) bool { return o.Route != Route{} && o.Decision == Waiting })
	u.Unread, u.StartedAt = false, now
	u.set(Running, now)
	return nil
}

// ErrOldRun: an agent that no longer has the unit wants to change it.
var ErrOldRun = errors.New("this unit has moved on, and this agent no longer works on it")

// In returns nil when the unit is in this run. Everything that comes from an
// agent or its node is checked with it, because a unit can be given to
// another agent while the first one is still going.
func (u *Unit) In(run int) error {
	if u.Status != Running || u.Run != run {
		return fmt.Errorf("%s: %w", u.Key, ErrOldRun)
	}
	return nil
}

// Fail: its agent would not start, went silent, or went over its limit. The
// note stays for the next run, because nothing may have come of it yet.
func (u *Unit) Fail(now time.Time) error {
	if err := u.must("fail", Running); err != nil {
		return err
	}
	note := u.Note
	defer func() { u.Note = note }()
	u.endRun(Failed, now)
	return nil
}

// HandIn: the agent produced an output, and goes on. The vessel type says
// whether a human has to decide on it. An output with the same URL as an
// earlier one is a new version of it, which needs a new decision.
func (u *Unit) HandIn(kind, url string, needsDecision bool, now time.Time) error {
	o := Output{Kind: kind, URL: url, Decision: NotNeeded}
	if needsDecision {
		o.Decision = Waiting
	}
	return u.handIn(o, now)
}

// Propose: the agent proposes where work should go, and goes on. A human
// always decides on it.
func (u *Unit) Propose(kind string, to Route, now time.Time) error {
	return u.handIn(Output{Kind: kind, URL: "route:" + to.Key.String(), Route: to, Decision: Waiting}, now)
}

func (u *Unit) handIn(o Output, now time.Time) error {
	if err := u.must("hand in an output of", Running); err != nil {
		return err
	}
	if o.Kind == "" || o.URL == "" {
		return fmt.Errorf("%s: an output needs a kind and a URL, got %q and %q", u.Key, o.Kind, o.URL)
	}
	if i := u.output(o.URL); i >= 0 {
		u.setOutput(i, o)
	} else {
		u.Outputs = append(slices.Clone(u.Outputs), o)
	}
	u.UpdatedAt = now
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

// Answer: a human answered, and the same agent goes on when it is its turn.
func (u *Unit) Answer(text string, now time.Time) error {
	if err := u.must("answer", InputRequired); err != nil {
		return err
	}
	u.Note, u.Returned = text, 0
	u.enqueue(now)
	return nil
}

// Done: the agent is finished. What it handed in decides where the unit goes.
func (u *Unit) Done(now time.Time) error {
	if err := u.must("end", Running); err != nil {
		return err
	}
	u.endRun(u.outcome(), now)
	return nil
}

// Retry: a human wants the same message tried again, and may add to the note.
func (u *Unit) Retry(note string, now time.Time) error {
	if err := u.must("retry", Failed); err != nil {
		return err
	}
	if u.Note != "" && note != "" {
		note = "\n\n" + note
	}
	u.Note += note
	u.Returned = 0
	u.enqueue(now)
	return nil
}

// Present: a human can decide on this version of the output at url. problem
// says what is wrong with it, if anything is, and unchecked that nothing has
// tested it.
func (u *Unit) Present(url, version, problem string, unchecked bool, now time.Time) error {
	i, err := u.waiting(url)
	if err != nil {
		return err
	}
	o := u.Outputs[i]
	o.Ready, o.Version, o.Problem, o.Unchecked = true, version, problem, unchecked
	u.setOutput(i, o)
	u.UpdatedAt = now
	return nil
}

// Withdraw: the output at url has changed since a human was asked to decide on
// it, so what they were shown is gone.
func (u *Unit) Withdraw(url string, now time.Time) error {
	i, err := u.waiting(url)
	if err != nil {
		return err
	}
	o := u.Outputs[i]
	o.Ready, o.Version, o.Problem, o.Unchecked = false, "", "", false
	u.setOutput(i, o)
	u.UpdatedAt = now
	return nil
}

// MaxReturns is how often an output goes back to its agent by itself.
const MaxReturns = 2

// Return: an output is broken, and its agent has to repair it. It is refused
// when the agent has had its chances.
func (u *Unit) Return(note string, now time.Time) error {
	if err := u.must("return", InReview); err != nil {
		return err
	}
	if u.Returned >= MaxReturns {
		return fmt.Errorf("%s: %w: it has been back %d times", u.Key, ErrStatus, u.Returned)
	}
	u.Returned++
	u.rework(note, now)
	return nil
}

// Revise: a human wants changes to what was handed in. The same agent makes
// them on the same branch.
func (u *Unit) Revise(note string, now time.Time) error {
	if err := u.must("ask for changes to", InReview); err != nil {
		return err
	}
	u.Returned = 0
	u.rework(note, now)
	return nil
}

// rework queues a unit in review again. Nobody can decide on its outputs until
// they are handed in again.
func (u *Unit) rework(note string, now time.Time) {
	for i, o := range u.Outputs {
		o.Ready, o.Version, o.Problem, o.Unchecked = false, "", "", false
		u.setOutput(i, o)
	}
	u.Note = note
	u.enqueue(now)
}

// Drop: a human wants nothing more of a unit that waits for them. What it has
// handed in and still waits is turned down.
func (u *Unit) Drop(now time.Time) error {
	if err := u.must("drop", InputRequired, Failed); err != nil {
		return err
	}
	for i, o := range u.Outputs {
		if o.Decision == Waiting {
			o.Decision, o.Ready, o.Problem = TurnedDown, false, ""
			u.setOutput(i, o)
		}
	}
	u.Note = ""
	u.set(Closed, now)
	return nil
}

// Accept: a human accepted the output at url, such as by merging it.
func (u *Unit) Accept(url string, now time.Time) error { return u.decide(url, Accepted, now) }

// TurnDown: a human turned down the output at url, such as by closing it.
func (u *Unit) TurnDown(url string, now time.Time) error { return u.decide(url, TurnedDown, now) }

// decide records a human's decision on an output. It moves only a unit in
// review: a queued, running, asking or failed one has more to do.
func (u *Unit) decide(url string, d Decision, now time.Time) error {
	i, err := u.waiting(url)
	if err != nil {
		return err
	}
	o := u.Outputs[i]
	o.Decision, o.Problem = d, ""
	u.setOutput(i, o)
	u.UpdatedAt = now
	if u.Status == InReview {
		u.set(u.outcome(), now)
	}
	return nil
}

// outcome is where the outputs leave a unit whose agent is finished: in review
// while one waits, landed when one was accepted or none needed a decision, and
// closed otherwise.
func (u *Unit) outcome() Status {
	has := func(d Decision) bool {
		return slices.ContainsFunc(u.Outputs, func(o Output) bool { return o.Decision == d })
	}
	switch {
	case has(Waiting):
		return InReview
	case has(Accepted), has(NotNeeded) && !has(TurnedDown):
		return Landed
	}
	return Closed
}

// endRun ends the agent's run. A message that arrived meanwhile queues the
// unit again, however the run ended.
func (u *Unit) endRun(next Status, now time.Time) {
	u.Note = ""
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

// output is the index of the output at url, or -1.
func (u *Unit) output(url string) int {
	return slices.IndexFunc(u.Outputs, func(o Output) bool { return o.URL == url })
}

// waiting is the index of the output at url, if a human has to decide on it.
func (u *Unit) waiting(url string) (int, error) {
	i := u.output(url)
	if i < 0 || u.Outputs[i].Decision != Waiting {
		return 0, fmt.Errorf("%s: no output at %q waits for a decision", u.Key, url)
	}
	return i, nil
}

// setOutput changes a copy of Outputs, so a copy of the unit never changes
// with it.
func (u *Unit) setOutput(i int, o Output) {
	u.Outputs = slices.Clone(u.Outputs)
	u.Outputs[i] = o
}

// ErrStatus: a unit in this status cannot take the step.
var ErrStatus = errors.New("not possible in this status")

func (u *Unit) must(do string, from ...Status) error {
	if !slices.Contains(from, u.Status) {
		return fmt.Errorf("%s: %w: cannot %s a unit that is %s", u.Key, ErrStatus, do, u.Status)
	}
	return nil
}

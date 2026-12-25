// Package unit holds one unit of work and the rules of its lifecycle: what a
// trigger hands in, which statuses there are, and what moves a unit from one
// to the next. It touches no disk, network or clock.
package unit

import (
	"slices"
	"time"
)

// Submission is what a trigger hands in.
type Submission struct {
	Key Key `json:"key"`
	// Message goes to the agent as it is. Flume does not read it.
	Message     string    `json:"message"`
	Priority    Priority  `json:"priority"`
	TriggerName string    `json:"trigger_name"`
	TriggeredBy string    `json:"triggered_by"`
	TriggeredAt time.Time `json:"triggered_at"`
	// Stands: a human has let exactly this work through, so it stays part
	// of the unit until that is over. An agent can fail before it has read it.
	Stands bool `json:"stands,omitempty"`
}

// Status is where a unit is in its lifecycle.
type Status string

const (
	// Queued: waiting for a node to start its agent.
	Queued Status = "queued"
	// Running: its agent is working on it.
	Running Status = "running"
	// InputRequired: the agent asked a human something and stopped.
	InputRequired Status = "input_required"
	// InReview: at least one of its outputs waits for a human's decision.
	InReview Status = "in_review"
	// Landed: something came of it. A human accepted an output, or none of its
	// outputs needed a decision.
	Landed Status = "landed"
	// Closed: nothing came of it. A human turned its outputs down, or there
	// was nothing to do.
	Closed Status = "closed"
	// Failed: it could not start, or its agent went silent or over its limit.
	Failed Status = "failed"
)

// Unfinished are the statuses of a unit that can still go on.
var Unfinished = []Status{Queued, Running, InputRequired, InReview, Failed}

// Unit is one piece of work as the server remembers it. There is one per key.
type Unit struct {
	// Submission is the newest one for the key.
	Submission
	Status Status `json:"status"`
	// Unread is true until an agent has been given the message.
	Unread bool `json:"unread"`
	// Note is what the agent is told on top of the message in its next run,
	// such as a human's answer.
	Note string `json:"note,omitempty"`
	// Run counts the unit's runs. It tells the agent that has the unit now
	// from one that had it before.
	Run int `json:"run,omitempty"`
	// Returned counts how often an output came back to the agent by itself
	// since the last word from a human or a trigger.
	Returned int `json:"returned,omitempty"`
	// Branch is where its agents work. A finished unit that gets a new message
	// gets a new one.
	Branch string `json:"branch,omitempty"`
	// RoutedTo is the node that runs the unit, or ran it last.
	RoutedTo string `json:"routed_to,omitempty"`
	// Given is the message its agent got. A newer one waits in Message.
	Given string `json:"given,omitempty"`
	Terms
	// Outputs are what its agent has handed in. A finished unit that gets a new
	// message starts again without any; the log still has the old ones.
	Outputs []Output `json:"outputs,omitempty"`
	// QueuedAt is when the unit last entered the queue.
	QueuedAt time.Time `json:"queued_at"`
	// StartedAt is when its agent last started.
	StartedAt time.Time `json:"started_at,omitzero"`
	UpdatedAt time.Time `json:"updated_at"`
	// Detail is what happened last. While the unit waits for a human it stays
	// what they need to know: the question an agent asked, or why
	// the unit failed. The store fills it in from the log.
	Detail string `json:"detail,omitempty"`
}

// NeedsHuman reports whether the unit goes on only when a human does something.
// A unit in review does once all of its outputs are ready.
func (u Unit) NeedsHuman() bool {
	switch u.Status {
	case InputRequired, Failed:
		return true
	case InReview:
		return !slices.ContainsFunc(u.With(Waiting), func(o Output) bool { return !o.Ready })
	}
	return false
}

// With returns the outputs that a decision was made about, or not yet.
func (u Unit) With(d Decision) (outputs []Output) {
	for _, o := range u.Outputs {
		if o.Decision == d {
			outputs = append(outputs, o)
		}
	}
	return outputs
}

// Terms are what a run keeps to from its start, whatever happens to the
// vessel's files meanwhile.
type Terms struct {
	// VesselVersion is the version of the vessel type its agent got.
	VesselVersion int `json:"vessel_version,omitempty"`
	// Allowance is how many minutes the run should take.
	Allowance int `json:"allowance_minutes,omitempty"`
}

// Output is one thing a unit produced, such as a pull request or a report.
type Output struct {
	// Kind is a name such as "pull_request". The unit treats every kind alike.
	Kind string `json:"kind"`
	// URL is where the output is, and tells the outputs of a unit apart. A
	// route is nowhere yet, so its URL is only a name.
	URL string `json:"url"`
	// Route is for an output that is one.
	Route    Route    `json:"route,omitzero"`
	Decision Decision `json:"decision"`
	// Ready is true once a human can decide on it: its checks are through, or
	// its agent could not get them through. Then Problem says what is wrong.
	Ready   bool   `json:"ready,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Unchecked: nothing has tested this version.
	Unchecked bool `json:"unchecked,omitempty"`
	// Version is exactly what the human would accept, such as a commit.
	Version string `json:"version,omitempty"`
}

// Route is a proposal to hand in work for another vessel.
type Route struct {
	Key      Key      `json:"key"`
	Message  string   `json:"message"`
	Priority Priority `json:"priority"`
}

// Decision is what a human made of an output.
type Decision string

const (
	// NotNeeded: the output is there to be read, and nobody has to decide.
	NotNeeded  Decision = "not_needed"
	Waiting    Decision = "waiting"
	Accepted   Decision = "accepted"
	TurnedDown Decision = "turned_down"
)

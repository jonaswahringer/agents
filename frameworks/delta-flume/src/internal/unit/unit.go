// Package unit holds one unit of work and the rules of its lifecycle: what a
// trigger hands in, which statuses there are, and what moves a unit from one
// to the next. It touches no disk, network or clock.
package unit

import "time"

// Submission is what a trigger hands in.
type Submission struct {
	Key Key `json:"key"`
	// Message goes to the agent as it is. Flume does not read it.
	Message     string    `json:"message"`
	Priority    Priority  `json:"priority"`
	TriggerName string    `json:"trigger_name"`
	TriggeredBy string    `json:"triggered_by"`
	TriggeredAt time.Time `json:"triggered_at"`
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
	// InReview: its pull request waits for a human.
	InReview Status = "in_review"
	// Landed: a human merged the pull request.
	Landed Status = "landed"
	// Closed: finished and nothing landed. The pull request was turned down,
	// or there was nothing to do.
	Closed Status = "closed"
	// Failed: it could not start, or its agent went silent or over its limit.
	Failed Status = "failed"
)

// Unit is one piece of work as flume remembers it. There is one per key.
type Unit struct {
	// Submission is the newest one for the key.
	Submission
	Status Status `json:"status"`
	// Unread is true until an agent has been given the message.
	Unread bool `json:"unread"`
	// RoutedTo is the node that runs the unit, or ran it last.
	RoutedTo string `json:"routed_to,omitempty"`
	// VesselVersion is the version of the vessel template its agent got.
	VesselVersion int    `json:"vessel_version,omitempty"`
	Links         []Link `json:"links,omitempty"`
	// QueuedAt is when the unit last entered the queue.
	QueuedAt time.Time `json:"queued_at"`
	// StartedAt is when its agent last started.
	StartedAt time.Time `json:"started_at,omitzero"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Link points at something that belongs to a unit, such as its pull request.
type Link struct {
	Kind LinkKind `json:"kind"`
	URL  string   `json:"url"`
	// PR says how a pull request stands. Other links leave it empty.
	PR PRState `json:"pr,omitempty"`
}

// LinkKind is what a link points at.
type LinkKind string

// PullRequest is a pull request the unit's agent opened.
const PullRequest LinkKind = "pull_request"

// PRState is how a pull request stands.
type PRState string

const (
	PROpen   PRState = "open"
	PRMerged PRState = "merged"
	PRClosed PRState = "closed"
)

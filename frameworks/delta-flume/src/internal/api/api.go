// Package api holds what goes over the line between the server and its
// callers. It is JSON over HTTP.
package api

import "github.com/jonaswahringer/delta-flume/src/internal/unit"

// Units is the path that takes a unit in: POST a Submission, get a Receipt.
const Units = "/units"

// Submission is one unit a caller hands in. All fields are required.
type Submission struct {
	Key         unit.Key      `json:"key"`
	Message     string        `json:"message"`
	Priority    unit.Priority `json:"priority"`
	TriggerName string        `json:"trigger_name"`
}

// Receipt says what became of a submission.
type Receipt struct {
	Result Result `json:"result"`
	// Status is the unit's status now.
	Status unit.Status `json:"status"`
}

// Result is what the server did with a submission.
type Result string

const (
	// Queued: the first message for this key.
	Queued Result = "queued"
	// Updated: a new message for a key the server knows.
	Updated Result = "updated"
	// Dropped: the unit already has this message, so nothing changed.
	Dropped Result = "dropped"
)

// Error is the body of every answer that is not a success.
type Error struct {
	Error string `json:"error"`
}

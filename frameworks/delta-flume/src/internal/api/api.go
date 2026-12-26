// Package api holds what goes over the line between the server and its
// callers. It is JSON over HTTP, and every request carries a token.
package api

import (
	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// The paths of the API, and what they take and answer.
const (
	// Triggers: POST a Trigger, get a Receipt.
	Triggers = "/triggers"
	// Projects: GET every project; POST one to add it.
	Projects = "/projects"
	// Tokens: GET every token; POST a NewToken, get a Secret; DELETE
	// Tokens/<name>.
	Tokens = "/tokens"
	// Me: GET the token the caller is using.
	Me = "/me"
)

// Trigger is one piece of work a caller hands in. All fields are required.
type Trigger struct {
	Key         unit.Key      `json:"key"`
	Message     string        `json:"message"`
	Priority    unit.Priority `json:"priority"`
	TriggerName string        `json:"trigger_name"`
}

// Receipt says what became of a trigger.
type Receipt struct {
	Result Result `json:"result"`
	// Status is the unit's status now.
	Status unit.Status `json:"status"`
}

// Result is what the server did with a trigger.
type Result string

const (
	// Queued: the first message for this key, so there is a new unit.
	Queued Result = "queued"
	// Updated: a new message for a key the server knows.
	Updated Result = "updated"
	// Dropped: the unit already has this message, so nothing changed.
	Dropped Result = "dropped"
)

// NewToken asks for a token.
type NewToken struct {
	Name string      `json:"name"`
	Kind access.Kind `json:"kind"`
}

// Secret is a new token's secret. The server cannot show it a second time.
type Secret struct {
	Secret string `json:"secret"`
}

// Error is the body of every answer that is not a success.
type Error struct {
	Error string `json:"error"`
}

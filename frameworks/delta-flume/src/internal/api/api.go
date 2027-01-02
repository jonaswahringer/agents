// Package api holds what goes over the line between the server and its
// callers. It is JSON over HTTP, and every request carries a token. Only a request
// to Join carries one that the server does not know yet.
package api

import (
	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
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
	// Units: GET every Unit that is not finished, or with ?all=1 every one.
	Units = "/units"
	// Retry: POST a Retried to queue a failed unit again.
	Retry = "/units/retry"
	// Sync: POST a Report from a node, get a Plan.
	Sync = "/nodes/sync"
	// Done and Ask: POST a Run or an Asked, from the node that has the run.
	Done = "/units/done"
	Ask  = "/units/ask"
	// Output: POST a HandedIn, from the node that has the run.
	Output = "/units/output"
	// Vessels: GET every Vessel, for an agent that sends work to them.
	Vessels = "/vessels"
	// PushDevices: GET their names; DELETE PushDevices/<name>. PushTest: POST a
	// PushTested to send a message.
	PushDevices = "/push/devices"
	PushTest    = "/push/test"
	// Invites: POST a NewInvite, get an Invite.
	Invites = "/invites"
	// Join: POST an AskToJoin with a new secret as the token, get a Joining;
	// GET with the same secret, get a Joined.
	Join = "/join"
	// Version: GET a Versioned.
	Version = "/version"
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

// Unit is a unit, and what keeps it from going on.
type Unit struct {
	unit.Unit
	// Waits says what a queued unit waits for, when it is more than its turn,
	// or that a running one's node has gone quiet.
	Waits string `json:"waits,omitempty"`
}

// Retried asks for a failed unit to be tried again.
type Retried struct {
	Key unit.Key `json:"key"`
	// Note goes to the agent. It can be empty.
	Note string `json:"note"`
}

// HandedIn is an output of a run. What it is and where it is, is known by now;
// whether a human has to decide on it is up to the vessel type.
type HandedIn struct {
	Run
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
	// Route is for an output that is one, in place of the URL.
	Route unit.Route `json:"route,omitzero"`
}

// Vessel is a vessel type, and its instances in every project.
type Vessel struct {
	// Type is its name and version, such as maintenance@1.
	Type string `json:"type"`
	// Outputs are the kinds of output it produces.
	Outputs   []string   `json:"outputs"`
	Rules     string     `json:"rules"`
	Instances []Instance `json:"instances"`
}

// Instance is one vessel in one project.
type Instance struct {
	// Path is what the keys of its units start with, such as
	// maintenance/tiro/docs.
	Path   string `json:"path"`
	Paused bool   `json:"paused"`
	Text   string `json:"text"`
}

// Report is what a node says about itself, every few seconds.
type Report struct {
	// Capacity is how many agents it runs at the same time.
	Capacity int `json:"capacity"`
	// Has is what an instance can need of a machine, such as macos.
	Has []string `json:"has"`
	// Ended are the runs that stopped without the agent saying it was
	// finished. A node repeats one until the server has answered.
	Ended []Ended `json:"ended"`
	// Holds are the branches of the units that it has a folder of. A node sends
	// them once it has got a Plan with Finished, because an older server refuses
	// a report with a field that it does not know.
	Holds []string `json:"holds,omitempty"`
}

// Run names one run of a unit.
type Run struct {
	Key unit.Key `json:"key"`
	Run int      `json:"run"`
}

// Ended is a run that stopped, and why.
type Ended struct {
	Run
	Reason string `json:"reason"`
}

// Asked is a question for a human, which ends the run.
type Asked struct {
	Run
	Question string `json:"question"`
}

// Plan is the answer to a Report.
type Plan struct {
	// Work is all that the node should be running. It starts what is new, and
	// stops what is not in it.
	Work []Work `json:"work"`
	// Finished are those of the branches it holds that nobody needs any more. It
	// must keep the others, because their work may exist nowhere else. It is
	// never null.
	Finished []string `json:"finished"`
	// Unfinished are the branches of every unit that can still go on. It is for
	// older nodes, which remove all others after 30 days.
	Unfinished []string `json:"unfinished"`
}

// Work is one unit that a node should be running.
type Work struct {
	Run
	// Repo is where to clone the project from, and Branch where to work.
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	// Allowance is how many minutes the unit should take.
	Allowance int `json:"allowance_minutes"`
	// Task is everything a new agent needs to know. It is empty while the
	// server cannot read the vessel's files; the node then waits with a start.
	Task string `json:"task"`
	// Outputs are the kinds of output the agent may hand in.
	Outputs []string `json:"outputs"`
	// ReadsWeb: it may search the web and read public pages.
	ReadsWeb bool `json:"reads_web"`
	// Check is the project's own command that checks a change, or "".
	Check string `json:"check"`
	// MayChangeCI: it may hand in changes to what runs in the project's CI.
	MayChangeCI bool `json:"may_change_ci"`
	// Update is only what is new, for the agent that had the unit before.
	Update string `json:"update"`
}

// NewInvite asks for a way into the inbox for a browser. A name lets several
// browsers be told apart; without one it is the caller's.
type NewInvite struct {
	Name string `json:"name"`
}

// Invite lets one browser in, once.
type Invite struct {
	// Link is where to open it. It is only a path when the server does not
	// know at which address the user's devices reach it.
	Link string `json:"link"`
}

// AskToJoin is a computer that wants to connect under this name.
type AskToJoin struct {
	Name string `json:"name"`
}

// Joining is a request that waits for the user.
type Joining struct {
	// Link is where the user decides, in the form that an Invite has.
	Link string `json:"link"`
	// Code is what the page behind the link shows too.
	Code string `json:"code"`
}

// Joined says what became of a request.
type Joined struct {
	State join.State `json:"state"`
	// Name is the computer's, once it is allowed. It can have a number at the
	// end, when there was one like it already.
	Name string `json:"name,omitempty"`
}

// Versioned is the version of the server's program, such as 0.1.3.
type Versioned struct {
	Version string `json:"version"`
}

// NewToken asks for a token.
type NewToken struct {
	Name string      `json:"name"`
	Kind access.Kind `json:"kind"`
}

// Secret is a new token's secret. The server cannot show it a second time.
type Secret struct {
	Secret string `json:"secret"`
}

// PushTested names the device that gets a test. Without a name, all do.
type PushTested struct {
	Name string `json:"name"`
}

// Error is the body of every answer that is not a success.
type Error struct {
	Error string `json:"error"`
}

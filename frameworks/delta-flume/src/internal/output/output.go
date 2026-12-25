// Package output says what delta-flume needs of the services that outputs go
// to, such as GitHub for pull requests. Each service has a package of its own.
package output

import "errors"

// The kinds of output that agents have a command for. A vessel type says which
// of them its agents may hand in.
const (
	PullRequest = "pull_request"
	Report      = "report"
	// Route is a proposal to hand in work for another vessel.
	Route = "route"
)

// ErrLater: the service has taken the acceptance, and carries it out later.
var ErrLater = errors.New("it is accepted, and goes in once everything it still waits for is through")

// Proposal is a change on a branch, for a human to merge.
type Proposal struct {
	// Origin is the project's repository.
	Origin string
	// Branch has the change, and is on origin. Base is where it should go.
	Branch, Base string
	Title, Body  string
}

// Status is how an output is doing where it is.
type Status struct {
	State State
	// Version names exactly what a human would accept now, such as a commit.
	Version string
	// Problem says in a few words what is wrong with a Broken one.
	Problem string
	// Unchecked: a Good one that nothing has tested.
	Unchecked bool
}

// State is where an output is on its way to a human's decision.
type State string

const (
	// Pending: its checks are still running.
	Pending State = "pending"
	// Good: nothing speaks against accepting it.
	Good State = "good"
	// Broken: a check failed, or it does not fit any more.
	Broken State = "broken"
	// Accepted and TurnedDown: a human has decided over there.
	Accepted   State = "accepted"
	TurnedDown State = "turned_down"
)

package node

import (
	"context"
	"os/exec"
)

// Runner starts one kind of agent, such as Claude Code. The node does the
// rest: it prepares the folder, and stops the agent.
type Runner interface {
	// Command is the program that works on a job until it is finished. It goes
	// on with the session it had in the job's folder, if there is one. The
	// agent must not reach anything that the job does not name.
	Command(Job) (*exec.Cmd, error)
	// Problem finds out from what the program printed why it stopped, or
	// returns "" when it saw no problem.
	Problem(output []byte) string
}

// Sweeper is a Runner that keeps something for a unit outside its folder, such
// as a sandbox. Sweep removes that of units that have no folder in runs any
// more, and ends what a crash has left running. The node asks for it each time
// after it has removed old folders. Runs can begin meanwhile.
type Sweeper interface {
	Sweep(ctx context.Context, runs string) error
}

// Job is what an agent works on, and with.
type Job struct {
	// Folder is where the runner can keep files of its own from one run of the
	// unit to the next. The agent cannot read it.
	Folder string
	// Repo is the project's checkout, where the agent works.
	Repo string
	// Task is for an agent that starts from nothing, and Update for one that
	// goes on.
	Task, Update string
	// Env is the whole environment of the program.
	Env []string
	// Temp is for temporary files. It is one of MayWrite, and its path is short.
	Temp string
	// MayWrite and MayRead are the folders besides Repo that the agent can use.
	MayWrite, MayRead []string
	// Private are folders that the agent must not read, except for what is in
	// MayRead and MayWrite.
	Private []string
	// ReadsWeb: the agent may search the web and read public pages. Its own
	// commands still reach nothing but Reach and the registries.
	ReadsWeb bool
	// Reach are the addresses on this machine that the agent has to reach,
	// such as 127.0.0.1:50000.
	Reach []string
}

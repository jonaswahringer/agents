package node

import "os/exec"

// Runner starts one kind of agent, such as Claude Code. The node does the
// rest: it prepares the folder, decides what comes next, and stops the agent.
// Nothing that a runner starts may reach anything that the job does not name.
type Runner interface {
	// Write is an agent that works on a job until it is finished. It goes on
	// with the session it had in the job's folder, if there is one.
	Write(Job) (*exec.Cmd, error)
	// Review is an agent that can only read, and always starts from nothing.
	// Its task asks for a Verdict.
	Review(Job) (*exec.Cmd, error)
	// Verdict reads it from what Review printed.
	Verdict(output []byte) (Verdict, error)
	// Check is a command of the project's. The agent has written what it runs,
	// so it is held back like the agent, and has no network.
	Check(job Job, command string) (*exec.Cmd, error)
	// Problem finds out from what the program printed why it stopped, or
	// returns "" when it saw no problem.
	Problem(output []byte) string
}

// Verdict is what a review came to.
type Verdict struct {
	// Problems have to be repaired before anyone else sees the work, and
	// Remarks are only worth knowing.
	Problems, Remarks []string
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
	// Env is the whole environment of the program. Only one that writes has the
	// pass for the flume commands in it.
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

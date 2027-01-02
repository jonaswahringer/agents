package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/api"
	"github.com/jonaswahringer/delta-flume/src/internal/steps"
)

// lead takes a run through its steps until the server knows how it ended. It
// fails when a step was cut off. What the steps before it came to is saved, so
// the next start goes on with that one.
func (n *Node) lead(ctx context.Context, a *agent, place place, held *os.File) error {
	for {
		p := a.now()
		a.log.Info("step begins", "round", p.Round, "step", string(p.Next))
		var found, remarks []string
		var err error
		switch p.Next {
		case steps.Write:
			if err := n.write(ctx, a, place, held); err != nil {
				return err
			}
			continue // the agent has said itself what came of it
		case steps.Verify:
			found, err = n.verify(ctx, a, place, held)
		case steps.Review:
			found, remarks, err = n.review(ctx, a, place, held)
		case steps.HandIn:
			found, err = n.handIn(ctx, a)
		case steps.Ask:
			return n.tell(ctx, func(ctx context.Context) error {
				return n.Server.Ask(ctx, api.Asked{Run: a.Run, Question: p.Question})
			})
		case steps.Done:
			return n.tell(ctx, func(ctx context.Context) error { return n.Server.Done(ctx, a.Run) })
		default:
			return fmt.Errorf("%s names an unknown step: %q", place.steps(), p.Next)
		}
		if err == nil {
			err = ctx.Err() // a step that was cut off has come to nothing
		}
		if err != nil {
			return err
		}
		if err := a.advance(func(p *steps.Progress) {
			if len(found) > 0 {
				p.Failed(found)
			} else {
				p.Passed(remarks)
			}
		}); err != nil {
			return err
		}
	}
}

// job is what every program of a run gets.
func (n *Node) job(a *agent, place place) Job {
	read, write := n.folders(a, place)
	return Job{
		Folder: place.folder, Repo: place.repo(), Env: n.env(place), Temp: place.tmp(),
		MayRead: read, MayWrite: write, Private: n.Private, ReadsWeb: a.ReadsWeb,
	}
}

// write lets the agent work until it says that it is finished, or asks.
func (n *Node) write(ctx context.Context, a *agent, place place, held *os.File) error {
	turn := a.listen()
	defer a.silence()
	job := n.job(a, place)
	job.Task, job.Update = toWriter(a.Work, a.now())
	job.Update += place.missing()
	job.Reach = []string{n.address, n.packages}
	job.Env = append(job.Env, "DELTA_FLUME_AGENT=http://"+n.address, "DELTA_FLUME_PASS="+turn.pass)
	cmd, err := n.Runner.Write(job)
	if err != nil {
		return stopped(err.Error())
	}
	started, err := place.start(cmd, held)
	if err != nil {
		return stopped(err.Error())
	}
	os.Remove(place.notes()) // the agent knows now

	working, enough := context.WithCancel(ctx)
	defer enough()
	go func() {
		select {
		case <-working.Done():
			return
		case <-turn.said:
		}
		select { // it may still say goodbye
		case <-working.Done():
		case <-time.After(grace):
			enough()
		}
	}()
	output, err := n.attend(working, a, place, started)
	if turn.isOver() {
		// Nothing of it may change what is checked now.
		return place.clear()
	}
	if gaveUp := (*gaveUp)(nil); ctx.Err() != nil || errors.As(err, &gaveUp) {
		return err
	}
	if problem := n.Runner.Problem(output); problem != "" {
		return stopped(problem)
	}
	if err != nil {
		return stopped(err.Error())
	}
	return errors.New("the agent stopped without saying that it was finished")
}

func stopped(why string) error { return errors.New("the agent stopped: " + why) }

// checkLimit is how long the project's check may take, as long as a command of
// the agent's own.
const checkLimit = 10 * time.Minute

var errSlow = errors.New("it took too long")

// verify finds out by itself whether a change holds. Nothing about a report or
// a route can be checked without an agent.
func (n *Node) verify(ctx context.Context, a *agent, place place, held *os.File) (found []string, err error) {
	change := a.now().Held.Change
	if change == nil {
		return nil, nil
	}
	differs, err := n.clones.of(a.Repo, a.Key.Project).Differs(ctx, place.repo(), change.Commit)
	if err != nil {
		return nil, fmt.Errorf("compare the checkout with the change: %w", err)
	}
	if len(differs) > 0 {
		const most = 20
		if more := len(differs) - most; more > 0 {
			differs = append(differs[:most:most], fmt.Sprintf("and %d more", more))
		}
		return []string{"Your checkout is not what you have handed in. These files differ, or are not committed:\n\n" + strings.Join(differs, "\n") +
			"\n\nCommit what belongs to the change, remove what does not or name it in .gitignore, and run flume pr again."}, nil
	}
	if a.Check == "" {
		return nil, nil
	}
	cmd, err := n.Runner.Check(n.job(a, place), a.Check)
	if err != nil {
		return nil, fmt.Errorf("the check could not start: %w", err)
	}
	checking, cancel := context.WithTimeoutCause(ctx, checkLimit, errSlow)
	defer cancel()
	output, err := n.execute(checking, a, place, held, cmd)
	failed := func(how string) []string {
		return []string{"`" + a.Check + "` " + how + ". This is the end of what it printed:\n\n" + end(string(output), 6000)}
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil, nil
	case errors.Is(err, errSlow):
		return failed("was stopped after " + spell(checkLimit)), nil
	case errors.As(err, &exit) && exit.Exited():
		return failed(fmt.Sprintf("failed with %d", exit.ExitCode())), nil
	}
	// Something has killed it, which says nothing about the change.
	return nil, fmt.Errorf("the check was cut off: %w", err)
}

// review has a second agent read what is held.
func (n *Node) review(ctx context.Context, a *agent, place place, held *os.File) (problems, remarks []string, err error) {
	job := n.job(a, place)
	if job.Task, err = n.toReviewer(ctx, a, place); err != nil {
		return nil, nil, err
	}
	cmd, err := n.Runner.Review(job)
	if err != nil {
		return nil, nil, fmt.Errorf("the review could not start: %w", err)
	}
	output, err := n.execute(ctx, a, place, held, cmd)
	if gaveUp := (*gaveUp)(nil); ctx.Err() != nil || errors.As(err, &gaveUp) {
		return nil, nil, err
	}
	verdict, unclear := n.Runner.Verdict(output)
	if unclear != nil {
		return nil, nil, fmt.Errorf("the review stopped: %w", errors.Join(unclear, err))
	}
	return verdict.Problems, verdict.Remarks, nil
}

// execute runs a program of the run to its end.
func (n *Node) execute(ctx context.Context, a *agent, place place, held *os.File, cmd *exec.Cmd) ([]byte, error) {
	started, err := place.start(cmd, held)
	if err != nil {
		return nil, err
	}
	return n.attend(ctx, a, place, started)
}

// attend waits for a program of the run, and has the watcher look after it.
func (n *Node) attend(ctx context.Context, a *agent, place place, p *process) ([]byte, error) {
	began := time.Now()
	defer func() { a.worked += time.Since(began) }()
	watched, giveUp := context.WithCancelCause(ctx)
	defer giveUp(nil)
	go watch(watched, giveUp, place.log(), n.Silence, time.Duration(a.Allowance)*minute, a.worked)
	return p.wait(watched)
}

// tell brings the server something, however long it is away. It fails when the
// server refuses it, or the run is stopped.
func (n *Node) tell(ctx context.Context, say func(context.Context) error) error {
	for {
		try, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := say(try)
		cancel()
		if err == nil || isRefusal(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(n.Every):
		}
	}
}

// end is the last part of a text.
func end(text string, most int) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	if len(text) > most {
		text = "…" + strings.ToValidUTF8(text[len(text)-most:], "")
	}
	return text
}

// Package steps is the order in which every run is worked through: write,
// verify, review and hand in. The node asks it what comes next, and never the
// agent.
package steps

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Step is one of them.
type Step string

const (
	// Write: an agent works on the unit.
	Write Step = "write"
	// Verify: the project's check runs on what it has handed in.
	Verify Step = "verify"
	// Review: a second agent reads it.
	Review Step = "review"
	// HandIn: it leaves this machine.
	HandIn Step = "hand in"
	// Ask and Done end the run: a human is asked something, or nothing is left
	// to do.
	Ask  Step = "ask"
	Done Step = "done"
)

// MaxRounds is how often an agent writes before a human is asked, even when
// each round finds something new.
const MaxRounds = 5

// Progress is how far a unit is. Its methods are the only way on.
type Progress struct {
	// Run is the run it is in, and Told what that run was told.
	Run  int    `json:"run"`
	Told string `json:"told"`
	// Round counts how often the agent has written, from 1.
	Round int  `json:"round"`
	Next  Step `json:"next"`
	// Held is what the agent has handed in and nobody else has seen yet.
	Held Held `json:"held"`
	// Found is what last sent the work back, and By the step that found it. It
	// stays until something else is found, so that the two can be compared. By
	// is empty once a human has had a say.
	Found []string `json:"found,omitempty"`
	By    Step     `json:"by,omitempty"`
	// Work is the sign of what was held then.
	Work string `json:"work,omitempty"`
	// Remarks are what the review noted besides, which sends nothing back.
	Remarks []string `json:"remarks,omitempty"`
	// Question is what a human is asked.
	Question string `json:"question,omitempty"`
}

// Held is work that waits for its check and its review.
type Held struct {
	Change  *Change      `json:"change,omitempty"`
	Reports []Report     `json:"reports,omitempty"`
	Routes  []unit.Route `json:"routes,omitempty"`
}

// Change is a commit that is in the node's clone, and its pull request.
type Change struct {
	Commit string `json:"commit"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// Report is one that is published, and that no human has been told of.
type Report struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Sum is that of its text.
	Sum string `json:"sum"`
}

// Start begins a run, or goes on with one that was cut off. A run that is told
// the same as the one before it goes on at the same step: a human has only
// tried again. One that is told something else begins with writing, and keeps
// what is held and was not repaired yet.
func (p *Progress) Start(run int, told string) {
	over := p.Next == Done || p.Next == Ask
	switch {
	case p.Next != "" && (p.Run == run || p.Told == told && !over):
		p.Run = run
		return
	case p.Next != Write && p.Next != Ask:
		p.Found = nil
	}
	*p = Progress{Run: run, Told: told, Round: 1, Next: Write, Held: p.Held, Found: p.Found}
}

// HoldChange keeps a change, in place of an earlier one.
func (p *Progress) HoldChange(c Change) { p.Held.Change = &c }

// HoldReport keeps a report, in place of one with the same name.
func (p *Progress) HoldReport(r Report) {
	p.Held.Reports = replace(p.Held.Reports, r, func(old Report) bool { return old.Name == r.Name })
}

// HoldRoute keeps a route, in place of one with the same key.
func (p *Progress) HoldRoute(r unit.Route) {
	p.Held.Routes = replace(p.Held.Routes, r, func(old unit.Route) bool { return old.Key == r.Key })
}

// replace changes a copy, so a copy of the progress never changes with it.
func replace[T any](all []T, one T, same func(T) bool) []T {
	return append(slices.DeleteFunc(slices.Clone(all), same), one)
}

// Wrote: the agent says that it is finished.
func (p *Progress) Wrote() {
	switch {
	case p.Held.empty():
		p.Next = Done
	case (p.By == Review || p.By == HandIn) && p.Work == p.Held.sign():
		p.stuck("The agent has changed nothing since")
	default:
		p.Next = Verify
	}
}

// Asks: the agent needs an answer from a human.
func (p *Progress) Asks(question string) { p.Question, p.Next = question, Ask }

// Passed: the step has found nothing. A review can still have remarks.
func (p *Progress) Passed(remarks []string) {
	switch p.Next {
	case Verify:
		p.Next = Review
	case Review:
		p.Remarks, p.Next = remarks, HandIn
	case HandIn:
		p.Held, p.Remarks, p.Next = Held{}, nil, Done
	}
}

// Failed: the step has found something, and the work goes back. When that makes
// no difference any more, a human is asked instead.
func (p *Progress) Failed(found []string) {
	again := p.By == p.Next && slices.EqualFunc(p.Found, found, alike)
	p.Found, p.By, p.Work = found, p.Next, p.Held.sign()
	switch {
	case again:
		p.stuck("It was the same the round before")
	case p.Round >= MaxRounds:
		p.stuck(fmt.Sprintf("That was round %d", p.Round))
	default:
		p.Round, p.Next = p.Round+1, Write
	}
}

// stuck asks a human about what was found last.
func (p *Progress) stuck(why string) {
	how := "Say how to go on. If a finding is wrong, say so too: the next review hears it."
	if p.By == Verify {
		how = "Say how to go on. If the check itself is wrong, change it in the project first: it is in the vessel's instance file."
	}
	shorter := make([]string, len(p.Found))
	for i, one := range p.Found {
		shorter[i] = short(one)
	}
	p.Asks(fmt.Sprintf("%s finds something that the agent does not get right. %s, so it goes no further by itself. Nothing was handed in.\n\n%s\n\n%s", p.By.Name(), why, List(shorter), how))
}

// short leaves out the middle of a long finding. What failed is often at the
// end of it.
func short(text string) string {
	const first, last = 400, 1000
	if len(text) <= first+last {
		return text
	}
	return strings.ToValidUTF8(text[:first], "") + "\n…\n" + strings.ToValidUTF8(text[len(text)-last:], "")
}

// Name is how a step is called in a sentence.
func (s Step) Name() string {
	return map[Step]string{Verify: "The check", Review: "The review", HandIn: "Handing it in"}[s]
}

// List writes findings or remarks as a list in Markdown.
func List(all []string) string {
	lines := make([]string, len(all))
	for i, one := range all {
		lines[i] = "- " + strings.ReplaceAll(strings.TrimSpace(one), "\n", "\n  ")
	}
	return strings.Join(lines, "\n")
}

var number = regexp.MustCompile(`[0-9]+`)

// alike says whether two findings are the same. Numbers do not count, because
// a check prints how long it took.
func alike(a, b string) bool {
	return number.ReplaceAllString(a, "0") == number.ReplaceAllString(b, "0")
}

func (h Held) empty() bool { return h.Change == nil && len(h.Reports) == 0 && len(h.Routes) == 0 }

// sign is the same for the same work.
func (h Held) sign() string {
	text, _ := json.Marshal(h)
	return fmt.Sprintf("%x", sha256.Sum256(text))
}

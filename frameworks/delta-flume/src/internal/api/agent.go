package api

// An agent does not talk to the server. Its node answers these paths on
// loopback, and each run has a pass of its own that works only there and only
// while the run goes on.
const (
	// AgentDone: POST nothing.
	AgentDone = "/done"
	// AgentAsk: POST a Question.
	AgentAsk = "/ask"
	// AgentPR: POST a Change, get a Link.
	AgentPR = "/pr"
	// AgentReport: POST a Document, get a Link.
	AgentReport = "/report"
)

// Question is what an agent needs to know from a human.
type Question struct {
	Question string `json:"question"`
}

// Change is what a pull request says. What it changes is on the unit's branch.
type Change struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Document is a report. Name is the name of its file.
type Document struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Link is where an output is now.
type Link struct {
	URL string `json:"url"`
}

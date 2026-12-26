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
	// AgentVessels: GET every Vessel. AgentPropose: POST a unit.Route.
	AgentVessels = "/vessels"
	AgentPropose = "/propose"
)

// Question is what an agent needs to know from a human.
type Question struct {
	Question string `json:"question"`
}

// Change is a pull request: what it says, and the commits.
type Change struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Pack holds the branch's commits. See repo.Pack.
	Pack []byte `json:"pack"`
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

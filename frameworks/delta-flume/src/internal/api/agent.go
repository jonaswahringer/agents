package api

// An agent does not talk to the server. Its node answers these paths on
// loopback, and each run has a pass of its own that works only there and only
// while the run goes on.
const (
	// AgentDone: POST nothing.
	AgentDone = "/done"
	// AgentAsk: POST a Question.
	AgentAsk = "/ask"
)

// Question is what an agent needs to know from a human.
type Question struct {
	Question string `json:"question"`
}

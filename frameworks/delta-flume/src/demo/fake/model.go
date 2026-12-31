// Package fake stands in for the model. Claude Code runs for real and uses its
// real tools, but what it does next comes from a list.
package fake

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Step is one thing that the agent does. One without a Tool is its last word.
type Step struct {
	Tool  string
	Input map[string]any
	Say   string
	// Tokens is how long the model says the conversation is, 100 if it is 0.
	Tokens int
}

// Bash is a step that runs a command.
func Bash(command string) Step {
	return Step{Tool: "Bash", Input: map[string]any{"command": command, "description": "Next step", "timeout": 600000}}
}

// Model answers as the model's API does.
type Model struct {
	Steps []Step
	// Login is the only one it takes.
	Login string
	mu    sync.Mutex
	// Seen are the results of the tools, in order. Wrong counts requests with
	// another login.
	Seen  []string
	Wrong int
	// Pictures are those among the results.
	Pictures [][]byte
	// Shortened counts how often Claude Code had the conversation summed up,
	// which it does when it gets long.
	Shortened int
	calls     map[string]bool
}

type block struct {
	Type    string          `json:"type"`
	Call    string          `json:"tool_use_id"`
	Text    string          `json:"text"`
	Content json.RawMessage `json:"content"`
	Source  struct {
		Data string `json:"data"`
	} `json:"source"`
}

func textOf(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []block
	json.Unmarshal(raw, &blocks)
	for _, b := range blocks {
		text += b.Text
		if b.Type == "image" {
			text += fmt.Sprintf("[a picture, %d KB]", len(b.Source.Data)*3/4/1024)
		}
	}
	return text
}

// Results are what the agent has seen so far.
func (m *Model) Results() (seen []string, pictures [][]byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.Seen), slices.Clone(m.Pictures)
}

func picturesIn(raw json.RawMessage) (all [][]byte) {
	var blocks []block
	json.Unmarshal(raw, &blocks)
	for _, b := range blocks {
		if picture, err := base64.StdEncoding.DecodeString(b.Source.Data); err == nil && b.Type == "image" {
			all = append(all, picture)
		}
	}
	return all
}

func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	login := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key := r.Header.Get("X-Api-Key"); key != "" {
		login = key
	}
	if login != m.Login {
		m.mu.Lock()
		m.Wrong++
		m.mu.Unlock()
		http.Error(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, http.StatusUnauthorized)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		fmt.Fprint(w, `{"input_tokens":100}`)
		return
	}
	var in struct {
		Model    string            `json:"model"`
		Stream   bool              `json:"stream"`
		Tools    []json.RawMessage `json:"tools"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	step, n := Step{Say: "ok"}, 0
	if len(in.Tools) > 3 { // smaller requests are Claude Code's own, such as for a title
		m.mu.Lock()
		defer m.mu.Unlock()
		last := ""
		// Results are gone from a conversation that was summed up, so they
		// are remembered here.
		for _, message := range in.Messages {
			last = textOf(message.Content)
			var blocks []block
			json.Unmarshal(message.Content, &blocks)
			for _, b := range blocks {
				if b.Type == "tool_result" && !m.calls[b.Call] {
					if m.calls == nil {
						m.calls = map[string]bool{}
					}
					m.calls[b.Call] = true
					m.Seen = append(m.Seen, textOf(b.Content))
					m.Pictures = append(m.Pictures, picturesIn(b.Content)...)
				}
			}
		}
		n = len(m.Seen)
		if strings.Contains(last, "detailed summary of") {
			m.Shortened++
			step = Step{Say: "<summary>The work goes on.</summary>"}
		} else if n < len(m.Steps) {
			step = m.Steps[n]
		} else {
			step = Step{Say: "Finished."}
		}
	}
	m.write(w, in.Model, in.Stream, n, step)
}

func (m *Model) write(w http.ResponseWriter, model string, stream bool, n int, step Step) {
	id, reason := fmt.Sprintf("msg_%d", n), "end_turn"
	content := map[string]any{"type": "text", "text": step.Say}
	start, delta := map[string]any{"type": "text", "text": ""}, map[string]any{"type": "text_delta", "text": step.Say}
	if step.Tool != "" {
		reason = "tool_use"
		input, _ := json.Marshal(step.Input)
		content = map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_%d", n), "name": step.Tool, "input": step.Input}
		start = map[string]any{"type": "tool_use", "id": content["id"], "name": step.Tool, "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": string(input)}
	}
	usage := map[string]any{"input_tokens": max(step.Tokens, 100), "output_tokens": 10}
	message := map[string]any{"id": id, "type": "message", "role": "assistant", "model": model, "content": []any{content}, "stop_reason": reason, "stop_sequence": nil, "usage": usage}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(message)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(kind string, data map[string]any) {
		data["type"] = kind
		text, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, text)
		w.(http.Flusher).Flush()
	}
	message["content"], message["stop_reason"] = []any{}, nil
	send("message_start", map[string]any{"message": message})
	send("content_block_start", map[string]any{"index": 0, "content_block": start})
	send("content_block_delta", map[string]any{"index": 0, "delta": delta})
	send("content_block_stop", map[string]any{"index": 0})
	send("message_delta", map[string]any{"delta": map[string]any{"stop_reason": reason, "stop_sequence": nil}, "usage": usage})
	send("message_stop", map[string]any{})
}

package fake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// GPT answers as OpenAI's Responses API does, for Codex. Its steps are shell
// commands.
type GPT struct {
	Commands []string
	// Login is the only one it takes.
	Login string
	mu    sync.Mutex
	// Seen are the results of the commands, in order. Wrong counts requests
	// with another login.
	Seen  []string
	Wrong int
	// Shortened counts how often Codex had the conversation summed up, which
	// it does when it gets long.
	Shortened int
	calls     map[string]bool
}

func (g *GPT) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+g.Login {
		g.Wrong++
		http.Error(w, `{"error":{"message":"invalid key"}}`, http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var in struct {
		Input []struct {
			Type    string          `json:"type"`
			Call    string          `json:"call_id"`
			Output  json.RawMessage `json:"output"`
			Content json.RawMessage `json:"content"`
		} `json:"input"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Results are gone from a conversation that was summed up, so they are
	// remembered here.
	for _, item := range in.Input {
		if strings.HasSuffix(item.Type, "_call_output") && !g.calls[item.Call] {
			if g.calls == nil {
				g.calls = map[string]bool{}
			}
			g.calls[item.Call] = true
			g.Seen = append(g.Seen, textOf(item.Output))
		}
	}
	n := len(g.Seen)
	item := map[string]any{"type": "message", "id": fmt.Sprintf("msg_%d", n), "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "Finished."}}}
	if last := in.Input[max(0, len(in.Input)-1):]; len(last) == 1 && strings.Contains(string(last[0].Content), "CONTEXT CHECKPOINT") {
		g.Shortened++
	} else if n < len(g.Commands) {
		command, _ := json.Marshal(g.Commands[n])
		item = map[string]any{
			"type": "custom_tool_call", "id": fmt.Sprintf("ctc_%d", n), "call_id": fmt.Sprintf("call_%d", n), "namespace": "functions", "name": "exec",
			"input": fmt.Sprintf("// @exec: {\"yield_time_ms\": 30000}\nconst r = await tools.exec_command({cmd: %s, yield_time_ms: 30000, login: false}); text(r.output);", command),
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(kind string, data map[string]any) {
		data["type"] = kind
		text, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, text)
		w.(http.Flusher).Flush()
	}
	id := fmt.Sprintf("resp_%d", n)
	send("response.created", map[string]any{"response": map[string]any{"id": id}})
	send("response.output_item.done", map[string]any{"output_index": 0, "item": item})
	send("response.completed", map[string]any{"response": map[string]any{"id": id, "usage": map[string]any{"input_tokens": len(body) / 4, "output_tokens": 10, "total_tokens": len(body)/4 + 10}}})
}

package door

import (
	"net/url"
	"slices"
	"strings"
)

// Codex lets an agent think with a GPT, with the login of the node. to is for
// tests.
func Codex(login, placeholder string, to *url.URL) Rule {
	return Rule{
		Host: "api.openai.com", Allow: []string{"POST /v1/responses"},
		Headers: []string{"User-Agent", "Originator", "Session-Id", "Thread-Id", "X-Client-Request-Id",
			"X-Codex-Exclude", "X-Codex-Exclude-Stream-Fields", "X-Codex-Beta-Features", "X-Codex-Window-Id", "X-Codex-Turn-Metadata", "X-Codex-Turn-State", "X-Openai-Internal-Codex-Responses-Lite"},
		Login: login, Placeholder: placeholder, Check: onlyCodex, Upstream: to,
	}
}

// onlyCodex lets a request through when the model can only answer, the same as
// onlyClaude. OpenAI's own tools search the web, run code there or call other
// services.
func onlyCodex(body []byte) (why string) {
	request, err := decode(body)
	if err != nil {
		return "the request to the model cannot be read: " + err.Error()
	}
	top, ok := request.(object)
	if !ok {
		return "the request to the model is not an object"
	}
	if why := top.only(inCodexRequest); why != "" {
		return why
	}
	if stored, ok := top["store"].(bool); !ok || stored { // it is kept unless told
		return "the answer would be kept outside"
	}
	if why := codexTools(top); why != "" {
		return why
	}
	if _, ok := top["input"].(string); ok {
		return ""
	}
	for item := range top.list("input") {
		// Without a type it is a message, or stands for something stored.
		if _, ok := item["type"]; !ok && item["role"] != nil && item["content"] != nil {
			item["type"] = "message"
		}
		if why := item.typed(inCodexItem); why != "" {
			return why
		}
		if why := codexTools(item); why != "" {
			return why
		}
		for _, part := range []string{"content", "output", "summary"} {
			if _, ok := item[part].(string); ok {
				continue
			}
			for said := range item.list(part) {
				if why := said.typed(inCodexContent); why != "" {
					return why
				}
				if from, ok := said["image_url"]; ok {
					if from, _ := from.(string); !strings.HasPrefix(from, "data:") {
						return "the model would load something from outside the sandbox"
					}
				}
			}
		}
	}
	return ""
}

var (
	inCodexRequest = []string{
		"model", "input", "instructions", "tools", "tool_choice", "parallel_tool_calls", "reasoning", "store", "stream", "stream_options",
		"include", "prompt_cache_key", "text", "client_metadata", "service_tier", "max_output_tokens",
	}
	inCodexItem = map[string][]string{
		"message":                 {"id", "role", "content", "status", "phase"},
		"reasoning":               {"id", "summary", "content", "encrypted_content", "status"},
		"function_call":           {"id", "call_id", "name", "namespace", "arguments", "status"},
		"function_call_output":    {"id", "call_id", "output", "status"},
		"custom_tool_call":        {"id", "call_id", "name", "namespace", "input", "status"},
		"custom_tool_call_output": {"id", "call_id", "name", "output", "status"},
		"additional_tools":        {"id", "role", "tools"},
		"compaction":              {"id", "encrypted_content"},
		"compaction_trigger":      {"id"},
	}
	inCodexContent = map[string][]string{
		"input_text": {"text"}, "output_text": {"text", "annotations", "logprobs"}, "refusal": {"refusal"},
		"summary_text": {"text"}, "reasoning_text": {"text"}, "input_image": {"image_url", "detail"},
	}
)

// codexTools: every tool runs in the sandbox. One of the type namespace holds
// others.
func codexTools(in object) (why string) {
	for tool := range in.list("tools") {
		kind, _ := tool["type"].(string)
		if kind == "namespace" {
			if why := codexTools(tool); why != "" {
				return why
			}
		} else if !slices.Contains([]string{"function", "custom"}, kind) {
			return "the model would use " + short(kind) + " by itself, outside the sandbox"
		}
	}
	return ""
}

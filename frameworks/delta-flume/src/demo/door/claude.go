package door

import (
	"net/url"
	"regexp"
)

// Claude lets an agent think with Claude, with the login of the node. to is
// for tests.
func Claude(login, placeholder string, to *url.URL) Rule {
	return Rule{
		Host: "api.anthropic.com", Allow: []string{"POST /v1/messages", "POST /v1/messages/count_tokens"},
		Headers: []string{"User-Agent", "X-App", "X-Claude-Code-Session-Id", "Anthropic-Version", "Anthropic-Beta", "Anthropic-Dangerous-Direct-Browser-Access", "X-Stainless-*"},
		Login:   login, Placeholder: placeholder, Check: onlyClaude, Upstream: to,
	}
}

// onlyClaude lets a request to Claude through when the model can only answer.
// The API can also do things by itself: fetch a web page, run a search, talk to
// another service, or load a picture from an address. Each of those would carry
// text from the sandbox to any site, through a host that is allowed. New ones
// come often, so only the parts that are known here pass.
func onlyClaude(body []byte) (why string) {
	request, err := decode(body)
	if err != nil {
		return "the request to the model cannot be read: " + err.Error()
	}
	top, ok := request.(object)
	if !ok {
		return "the request to the model is not an object"
	}
	if why := top.only(inRequest); why != "" {
		return why
	}
	for tool := range top.list("tools") {
		if why := tool.runs(); why != "" {
			return why
		}
	}
	if why := claudeSays(top["system"]); why != "" {
		return why
	}
	for message := range top.list("messages") {
		if why := message.only([]string{"role", "content", "output_config"}); why != "" {
			return why
		}
		if why := claudeSays(message["content"]); why != "" {
			return why
		}
	}
	return ""
}

var (
	// inRequest are the parts of a request that do nothing outside the sandbox.
	inRequest = []string{
		"model", "messages", "system", "max_tokens", "metadata", "stop_sequences", "stream", "temperature", "top_k", "top_p",
		"tools", "tool_choice", "thinking", "service_tier", "context_management", "output_config", "output_format", "speed", "cache_control", "diagnostics",
	}
	// local are the tools that the sandbox runs itself.
	local = regexp.MustCompile(`^(custom|(bash|text_editor|memory|tool_search_tool_regex|tool_search_tool_bm25)_\d{8})$`)
	// inBlock are the parts of a message that only say something, by their type.
	inBlock = map[string][]string{
		"text":              {"text", "citations"},
		"thinking":          {"thinking", "signature"},
		"redacted_thinking": {"data"},
		"tool_use":          {"id", "name", "input", "caller"},
		"tool_result":       {"tool_use_id", "content", "is_error"},
		"tool_reference":    {"tool_name"},
		"image":             {"source"},
		"document":          {"source", "title", "context", "citations"},
		"compaction":        {"content"},
		// Tools that come and go in the middle of a conversation, by name.
		"tool_addition": {"tool"},
		"tool_removal":  {"tool"},
	}
	inTool = map[string][]string{"tool_reference": {"name", "tool_name"}, "tool_definition": {"definition"}}
	// inSource are the pictures and documents that come with the request.
	inSource = map[string][]string{
		"base64": {"media_type", "data"}, "text": {"media_type", "data"}, "content": {"content"},
	}
)

// claudeSays checks what a message says: a text, or a list of blocks.
func claudeSays(content any) (why string) {
	if _, ok := content.(string); ok || content == nil {
		return ""
	}
	list, ok := content.([]any)
	if !ok {
		return "the request to the model has a message of a kind that the door does not know"
	}
	for _, one := range list {
		block, ok := one.(object)
		if !ok {
			return "the request to the model has a message of a kind that the door does not know"
		}
		if why := block.typed(inBlock); why != "" {
			return why
		}
		if tool, ok := block["tool"]; ok {
			tool, _ := tool.(object)
			if why := tool.typed(inTool); why != "" {
				return why
			}
			if definition, ok := tool["definition"]; ok {
				definition, _ := definition.(object)
				if why := definition.runs(); definition == nil || why != "" {
					return "the model would get a tool in the middle of the conversation: " + why
				}
			}
		}
		if source, ok := block["source"]; ok {
			source, ok := source.(object)
			if !ok {
				return "the model would load something from outside the sandbox"
			}
			if why := source.typed(inSource); why != "" {
				return "the model would load something from outside the sandbox: " + why
			}
			if why := claudeSays(source["content"]); why != "" {
				return why
			}
		}
		if why := claudeSays(block["content"]); why != "" {
			return why
		}
	}
	return ""
}

// runs: a tool that the model could use runs in the sandbox.
func (o object) runs() (why string) {
	kind, _ := o["type"].(string)
	if _, ok := o["type"]; !ok || local.MatchString(kind) {
		return ""
	}
	return "the model would use " + short(kind) + " by itself, outside the sandbox"
}

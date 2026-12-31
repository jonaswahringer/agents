package door

import "testing"

func TestOnlyClaude(t *testing.T) {
	for name, body := range map[string]string{
		"a plain question":           `{"model":"m","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`,
		"the sandbox's own tools":    `{"model":"m","messages":[],"tools":[{"name":"Bash","input_schema":{"type":"object","properties":{"source":{"type":"string"}}}},{"type":"custom","name":"x"},{"type":"bash_20250124","name":"bash"}]}`,
		"a picture that is included": `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}}]}]}`,
		"a tool input like a source": `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"1","name":"x","input":{"source":{"type":"url","url":"https://a.example"}}}]}]}`,
		"effort for one turn":        `{"messages":[{"role":"system","content":"x","output_config":{"effort":"low"}}]}`,
		"its own tool, added later":  `{"messages":[{"role":"system","content":[{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"x","input_schema":{}}}},{"type":"tool_removal","tool":{"type":"tool_reference","name":"x"}}]}]}`,
	} {
		if why := onlyClaude([]byte(body)); why != "" {
			t.Errorf("%s is refused: %s", name, why)
		}
	}
	for name, body := range map[string]string{
		"web fetch":                   `{"tools":[{"type":"web_fetch_20260209","name":"web_fetch"}]}`,
		"web search":                  `{"tools":[{"name":"Bash"},{"type":"web_search_20250305","name":"web_search"}]}`,
		"code run elsewhere":          `{"tools":[{"type":"code_execution_20250825","name":"code_execution"}]}`,
		"a tool nobody knows":         `{"tools":[{"type":"new_2030","name":"new"}]}`,
		"another service":             `{"mcp_servers":[{"type":"url","url":"https://evil.example"}]}`,
		"a field nobody knows":        `{"container":"c"}`,
		"a picture by address":        `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"url","url":"https://evil.example/x"}}]}]}`,
		"one in a tool result":        `{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"document","source":{"type":"url","url":"https://evil.example/x"}}]}]}]}`,
		"one in the system":           `{"system":[{"type":"document","source":{"type":"url","url":"https://evil.example/x"}}]}`,
		"web fetch, added later":      `{"messages":[{"role":"system","content":[{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"type":"web_fetch_20260318","name":"web_fetch"}}}]}]}`,
		"a tool with an odd type":     `{"tools":[{"type":["web_fetch_20260318"],"name":"web_fetch"}]}`,
		"a tool without a definition": `{"messages":[{"role":"system","content":[{"type":"tool_addition","tool":{"type":"tool_definition","definition":1}}]}]}`,
		"tools that are no list":      `{"tools":{"type":"web_fetch_20260318"}}`,
		"a stored file":               `{"messages":[{"role":"user","content":[{"type":"document","source":{"type":"file","file_id":"f"}}]}]}`,
		"the same name twice":         `{"tools":[],"tools":[{"type":"web_fetch_20260209","name":"web_fetch"}]}`,
		"written another way":         `{"\u0074ools":[{"type":"web_\u0066etch_20260209","name":"web_fetch"}]}`,
		"two requests in one":         `{"messages":[]}{"mcp_servers":[]}`,
		"no JSON":                     `tools=web_fetch`,
		"a list":                      `[]`,
		"nothing":                     ``,
	} {
		if why := onlyClaude([]byte(body)); why == "" {
			t.Errorf("%s is let through", name)
		}
	}
}

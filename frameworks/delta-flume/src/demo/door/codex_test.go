package door

import "testing"

func TestOnlyCodex(t *testing.T) {
	for name, body := range map[string]string{
		"a plain question":      `{"model":"m","store":false,"input":"hi"}`,
		"what Codex sends":      `{"model":"m","store":false,"input":[{"type":"additional_tools","id":"a","role":"developer","tools":[{"type":"namespace","name":"functions","tools":[{"type":"custom","name":"exec"},{"type":"function","name":"wait"}]}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`,
		"a tool and its result": `{"store":false,"input":[{"type":"custom_tool_call","call_id":"1","name":"exec","input":"text(1)"},{"type":"custom_tool_call_output","call_id":"1","output":[{"type":"input_text","text":"1"}]},{"type":"function_call_output","call_id":"2","output":"x"}]}`,
		"an included picture":   `{"store":false,"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AA"}]}]}`,
	} {
		if why := onlyCodex([]byte(body)); why != "" {
			t.Errorf("%s is refused: %s", name, why)
		}
	}
	for name, body := range map[string]string{
		"web search":              `{"store":false,"tools":[{"type":"web_search"}]}`,
		"web search, hidden":      `{"store":false,"input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"x","tools":[{"type":"web_search"}]}]}]}`,
		"another service":         `{"store":false,"tools":[{"type":"mcp","server_url":"https://evil.example"}]}`,
		"code run elsewhere":      `{"store":false,"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]}`,
		"a picture by address":    `{"store":false,"input":[{"role":"user","content":[{"type":"input_image","image_url":"https://evil.example/x"}]}]}`,
		"one in a tool's result":  `{"store":false,"input":[{"type":"function_call_output","call_id":"1","output":[{"type":"input_image","image_url":"https://evil.example/x"}]}]}`,
		"a file by address":       `{"store":false,"input":[{"role":"user","content":[{"type":"input_file","file_url":"https://evil.example/x"}]}]}`,
		"a stored file":           `{"store":false,"input":[{"role":"user","content":[{"type":"input_image","file_id":"f"}]}]}`,
		"a stored prompt":         `{"store":false,"prompt":{"id":"p"}}`,
		"an answer that is kept":  `{"store":true,"input":"x"}`,
		"work in the background":  `{"store":false,"background":true,"input":"x"}`,
		"tools that are no list":  `{"store":false,"tools":{"type":"web_search"}}`,
		"content that is no list": `{"store":false,"input":[{"role":"user","content":{"type":"input_image","image_url":"https://evil.example/x"}}]}`,
	} {
		if why := onlyCodex([]byte(body)); why == "" {
			t.Errorf("%s is let through", name)
		}
	}
}

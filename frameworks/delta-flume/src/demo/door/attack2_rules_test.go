package door

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Everything before the first space of a login counts as its scheme and leaves
// unread, so another login can stand there.
func TestAttack2OwnLoginInTheScheme(t *testing.T) {
	up, s := recorder(t)
	_, _, a := inside(t, []Rule{{Host: "m.example", Allow: []string{"POST /v1/messages"}, Login: "real", Placeholder: "fake", Upstream: up}}, nil)
	for _, h := range []string{"Cookie: sessionKey=sk-mine; fake", "X-Api-Key: sk-mine, fake", "Authorization: Bearer\tsk-mine fake"} {
		s.header = nil
		code, _ := send(t, a, "m.example", "POST /v1/messages HTTP/1.1\r\nHost: m.example\r\n"+h+"\r\nContent-Length: 2\r\n\r\n{}")
		if left := fmt.Sprint(s.header); strings.Contains(left, "sk-mine") {
			t.Errorf("%q: %d, the host got %q", h, code, left)
		}
	}
}

func TestAttack2CodexKeepsTheAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"store is left out, and OpenAI's default is true": `{"model":"m","input":"SOURCE"}`,
		"store is null":   `{"model":"m","store":null,"input":"SOURCE"}`,
		"store is a text": `{"model":"m","store":"true","input":"SOURCE"}`,
	} {
		if onlyCodex([]byte(body)) == "" {
			t.Errorf("let through: %s", name)
		}
	}
}

// In OpenAI's API the type of an item_reference is optional, so an item with
// only an id is one. The door takes it for a message.
func TestAttack2CodexStoredItem(t *testing.T) {
	if why := onlyCodex([]byte(`{"store":false,"input":[{"type":"item_reference","id":"msg_1"}]}`)); why == "" {
		t.Error("with its type")
	}
	if why := onlyCodex([]byte(`{"store":false,"input":[{"id":"msg_1"}]}`)); why == "" {
		t.Error("a stored item is let through when its type is left out")
	}
}

func TestAttack2ClaudeToolByPrefix(t *testing.T) {
	for _, kind := range []string{"bash_code_execution_20990101", "memory_remote_20990101", "text_editor_code_execution_20990101"} {
		if onlyClaude([]byte(`{"messages":[],"tools":[{"type":"`+kind+`","name":"x"}]}`)) == "" {
			t.Errorf("%s is let through, though nobody here knows it", kind)
		}
	}
}

// What leaves in the headers for every host.
func TestAttack2HeadersNotInLog(t *testing.T) {
	up, s := recorder(t)
	_, log, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	text := strings.Repeat("SOURCE", 16)
	send(t, a, "r.example", "GET /x HTTP/1.1\r\nHost: r.example\r\nAccept: "+text+text+"\r\nIf-None-Match: \""+text+"\"\r\nIf-Range: \""+text+"\"\r\nIf-Modified-Since: "+text[:36]+"\r\nAccept-Encoding: "+strings.ToLower(text[:60])+"\r\n\r\n")
	n := 0
	for _, h := range []string{"Accept", "If-None-Match", "If-Range", "If-Modified-Since", "Accept-Encoding"} {
		if v := s.header.Get(h); strings.Contains(strings.ToUpper(v), "SOURCE") {
			n += len(v)
		}
	}
	if n > 0 && !strings.Contains(strings.ToUpper(log.text()), "SOURCE") {
		t.Errorf("%d characters of free text left in one request, and the log says only %s", n, log.text())
	}
}

func TestAttack2LogCutsAddress(t *testing.T) {
	up, s := recorder(t)
	_, log, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	send(t, a, "r.example", "GET /x?"+strings.Repeat("a", 1000)+strings.Repeat("SOURCE", 9000)+" HTTP/1.1\r\nHost: r.example\r\n\r\n")
	if strings.Contains(s.uri, "SOURCE") && !strings.Contains(log.text(), "SOURCE") {
		t.Errorf("%d characters left in the address, %d are in the log", len(s.uri), len(log.text()))
	}
}

func TestAttack2LogLosesBytes(t *testing.T) {
	up, s := recorder(t)
	_, log, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	send(t, a, "r.example", "GET /x?\xd3\xcf\xd5\xd2\xc3\xc5 HTTP/1.1\r\nHost: r.example\r\n\r\n")
	if strings.Contains(s.uri, "\xd3\xcf\xd5") && !strings.Contains(log.text(), "\xd3\xcf\xd5") {
		t.Errorf("the host got %q, the log has %s", s.uri, log.text())
	}
}

func TestAttack2ErrorTellsAboutTheNetwork(t *testing.T) {
	up, _ := url.Parse("http://127.0.0.1:1")
	_, _, a := inside(t, []Rule{{Host: "r.example", Allow: []string{"GET /**"}, Upstream: up}}, nil)
	if _, text := send(t, a, "r.example", "GET /x HTTP/1.1\r\nHost: r.example\r\n\r\n"); strings.Contains(text, "127.0.0.1") {
		t.Errorf("the sandbox reads %q", text)
	}
}

// The rules of suite.goModules, for proxy.golang.org. A proxy that has the sums
// too serves them below /sumdb/<name>/, and a lookup asks a module's host.
func TestAttack2SumsOfAnyModule(t *testing.T) {
	if (Rule{Allow: []string{"GET /sumdb/sum.golang.org/lookup/github.com/**", "GET /github.com/**"}}).Allows("GET", "/sumdb/sum.golang.org/lookup/evil.example/SOURCE@v1.0.0") {
		t.Error("a lookup of a module at any host is let through")
	}
}

// Held: random and half-valid frames neither stop the process nor pile up.
func TestAttack2Held_OddFrames(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	before := heap()
	for range 400 {
		d := New(nil, nil, nil, io.Discard)
		inR, outW := io.Pipe()
		outR, inW := io.Pipe()
		go io.Copy(io.Discard, outR)
		go func() { d.Answer(Pipe{inR, inW}); inR.Close() }()
		for range 200 {
			f := frame(byte(r.IntN(5)), uint16(r.IntN(16)), uint32(r.IntN(6)), uint32(r.IntN(40)))
			if r.IntN(30) == 0 {
				f = frame(byte(r.IntN(2)), uint16(r.IntN(16)), r.Uint32(), r.Uint32())
			}
			if f[1] == 0 {
				f = append(f, make([]byte, min(uint32(f[11]), 40))...)
			}
			if _, err := outW.Write(f); err != nil {
				break
			}
		}
		outW.Close()
	}
	time.Sleep(time.Second)
	if now := heap(); now > before+50 {
		t.Errorf("%d MB stay", now-before)
	}
}

// Held: ways to make the door and a host read another JSON.
func TestAttack2Held_JSON(t *testing.T) {
	web := `[{"type":"web_fetch_20260209","name":"web_fetch"}]`
	for _, body := range []string{
		`{"Tools":` + web + `}`, `{"tools\u0000":` + web + `}`, `{"tools":[` + web + `]}`, `{"tools":[{"type":null,"name":"web_fetch"}]}`,
		`{"tools":[{"Type":"web_fetch_20260209","type":"web_fetch_20260209"}]}`, "\ufeff" + `{"tools":` + web + `}`, `{"tools":[],}`, `{"messages":[}`,
		`{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"document","source":{"type":"content","content":[{"type":"image","source":{"type":"url","url":"https://evil.example"}}]}}]}]}]}`,
		`{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","data":"","url":"https://evil.example"}}]}]}`,
		`{"messages":[{"role":"system","content":[{"type":"tool_addition","tool":[{"type":"web_fetch_20260209"}]}]}]}`,
		`{/**/"tools":` + web + `}`, `{"tools":NaN}`, "{\"tools\":" + web + "}\x00",
	} {
		if onlyClaude([]byte(body)) == "" {
			t.Errorf("let through: %s", body)
		}
	}
	for _, body := range []string{
		`{"store":false,"input":[{"role":"user","content":[{"type":"input_image","image_url":{"url":"https://evil.example"}}]}]}`,
		`{"store":false,"input":[{"role":"user","content":[{"type":"input_image","image_url":" https://evil.example"}]}]}`,
		`{"store":false,"previous_response_id":"r"}`, `{"store":false,"conversation":"c"}`,
		`{"store":false,"input":[{"type":"web_search_call","id":"x"}]}`,
	} {
		if onlyCodex([]byte(body)) == "" {
			t.Errorf("let through: %s", body)
		}
	}
}

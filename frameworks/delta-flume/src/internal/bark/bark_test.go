package bark

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

const key = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

// server is a Bark server that remembers what it gets.
type server struct {
	*httptest.Server
	paths  []string
	bodies [][]byte
	answer http.HandlerFunc
}

func newServer(t *testing.T) *server {
	s := &server{answer: func(http.ResponseWriter, *http.Request) {}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.paths, s.bodies = append(s.paths, r.URL.Path), append(s.bodies, body)
		s.answer(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

// read does what the app does with the newest message.
func (s *server) read(t *testing.T) (outside, inside map[string]string) {
	t.Helper()
	json.Unmarshal(s.bodies[len(s.bodies)-1], &outside)
	block, _ := aes.NewCipher([]byte(key))
	gcm, _ := cipher.NewGCM(block)
	secret, _ := base64.StdEncoding.DecodeString(outside["ciphertext"])
	plain, err := gcm.Open(nil, []byte(outside["iv"]), secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(plain, &inside)
	return outside, inside
}

var lodash = push.Message{ID: "abc", Title: "Review: lodash", Body: "4.17.21 – „neu“ <b> & co", URL: "https://pr"}

func TestSend(t *testing.T) {
	s := newServer(t)
	s.answer = func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "me" || password != "p w" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}
	to := push.Device{Name: "iphone", Key: key, Address: strings.Replace(s.URL, "://", "://me:p%20w@", 1) + "/devicekey/"}
	if err := New().Send(t.Context(), to, lodash); err != nil {
		t.Fatal(err)
	}
	out, in := s.read(t)
	if out["device_key"] != "devicekey" || out["id"] != "abc" || len(out) != 4 || strings.Contains(string(s.bodies[0]), "lodash") {
		t.Errorf("on the way everyone can read %s", s.bodies[0])
	}
	if in["title"] != lodash.Title || in["body"] != lodash.Body || in["url"] != lodash.URL || in["level"] != "passive" {
		t.Errorf("the device reads %v", in)
	}
	// The same message again must not look the same: in GCM, an iv that comes
	// twice gives the texts away.
	if err := New().Send(t.Context(), to, lodash); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.read(t); again["iv"] == out["iv"] || again["ciphertext"] == out["ciphertext"] {
		t.Error("two messages have the same iv")
	}
	to.Address = strings.Replace(to.Address, "/devicekey", "/bark/devicekey", 1)
	if err := New().Send(t.Context(), to, lodash); err != nil || s.paths[0] != "/push" || s.paths[2] != "/bark/push" {
		t.Errorf("paths %v, %v", s.paths, err)
	}
}

func TestSendTooMuch(t *testing.T) {
	s := newServer(t)
	to := push.Device{Key: key, Address: s.URL + "/devicekey"}
	for name, m := range map[string]push.Message{
		"text":    {ID: "abc", Title: "Question", Body: strings.Repeat("ü<\n", 2000), URL: "https://pr"},
		"address": {ID: "abc", Title: "Question", Body: strings.Repeat("why? ", 100), URL: "https://" + strings.Repeat("x", 5000)},
	} {
		if err := New().Send(t.Context(), to, m); err != nil {
			t.Fatal(err)
		}
		size := len(s.bodies[len(s.bodies)-1])
		_, in := s.read(t)
		if size > most || in["title"] != "Question" || len(in["body"]) < 400 {
			t.Errorf("a long %s: %d bytes, title %q and %d bytes of text", name, size, in["title"], len(in["body"]))
		}
	}
}

func TestSendErrors(t *testing.T) {
	s := newServer(t)
	to := push.Device{Key: key, Address: s.URL + "/devicekey"}
	// Bark's server names the device's key in its answers.
	s.answer = func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no devicekey", http.StatusBadRequest) }
	err := New().Send(t.Context(), to, lodash)
	if !errors.Is(err, push.ErrRefused) || !strings.Contains(err.Error(), "400") || strings.Contains(err.Error(), "devicekey") {
		t.Errorf("refused: %v", err)
	}
	other := newServer(t)
	s.answer = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}
	if err := New().Send(t.Context(), to, lodash); !errors.Is(err, push.ErrRefused) || len(other.paths) > 0 {
		t.Errorf("sent on to another server: %v, %v", err, other.paths)
	}
	s.Close()
	if err := New().Send(t.Context(), to, lodash); err == nil || errors.Is(err, push.ErrRefused) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("the server is away: %v", err)
	}
}

func TestCheck(t *testing.T) {
	for address, ok := range map[string]bool{
		"https://bark.example/key": true, "http://100.64.0.1:8080/key/": true, "https://u:p@bark.example/key": true, "https://bark.example/bark/key": true, "http://mini.tail1.ts.net/key": true,
		"": false, "key": false, "https://bark.example": false, "https://bark.example/": false, "ftp://bark.example/key": false, "https:///key": false,
		"http://bark.example/key": false, "http://8.8.8.8/key": false,
	} {
		err := New().Check(address)
		if (err == nil) != ok || err != nil && (!errors.Is(err, push.ErrAddress) || len(address) > 5 && strings.Contains(err.Error(), address)) {
			t.Errorf("%q: %v", address, err)
		}
	}
}

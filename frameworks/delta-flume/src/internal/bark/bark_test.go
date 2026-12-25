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

func TestSend(t *testing.T) {
	var got map[string]string
	var raw []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		json.Unmarshal(raw, &got)
		user, password, _ := r.BasicAuth()
		if r.URL.Path != "/push" || user != "me" || password != "p w" {
			http.Error(w, `{"code":401,"message":"who are you?"}`, http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	to := push.Device{Name: "iphone", Key: key, Address: strings.Replace(server.URL, "://", "://me:p%20w@", 1) + "/devicekey/an example"}
	m := push.Message{ID: "abc", Title: "Review: lodash", Body: "4.17.21 – „neu“", URL: "https://pr"}
	if err := New().Send(t.Context(), to, m); err != nil {
		t.Fatal(err)
	}
	if got["device_key"] != "devicekey" || got["id"] != "abc" || len(got) != 4 || strings.Contains(string(raw), "lodash") {
		t.Errorf("on the way everyone can read %s", raw)
	}
	block, _ := aes.NewCipher([]byte(key))
	gcm, _ := cipher.NewGCM(block)
	secret, _ := base64.StdEncoding.DecodeString(got["ciphertext"])
	plain, err := gcm.Open(nil, []byte(got["iv"]), secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	var text map[string]string
	json.Unmarshal(plain, &text)
	if text["title"] != m.Title || text["body"] != m.Body || text["url"] != m.URL || text["level"] != "passive" {
		t.Errorf("the device reads %s", plain)
	}

	to.Address = server.URL + "/devicekey"
	if err := New().Send(t.Context(), to, m); err == nil || !strings.Contains(err.Error(), "who are you?") {
		t.Errorf("without the login: %v", err)
	}
	server.Close()
	if err := New().Send(t.Context(), to, m); err == nil || strings.Contains(err.Error(), "devicekey") {
		t.Errorf("the server is away: %v", err)
	}
}

func TestCheck(t *testing.T) {
	for address, ok := range map[string]bool{
		"https://bark.example/key": true, "http://100.64.0.1:8080/key/": true, "https://u:p@bark.example/key": true,
		"": false, "key": false, "https://bark.example": false, "https://bark.example/": false, "ftp://bark.example/key": false, "https:///key": false,
	} {
		err := New().Check(address)
		if (err == nil) != ok || err != nil && (!errors.Is(err, push.ErrAddress) || len(address) > 5 && strings.Contains(err.Error(), address)) {
			t.Errorf("%q: %v", address, err)
		}
	}
}

package bark

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

var iphone = push.Device{Name: "iphone", Code: "code", Address: strings.Repeat("a1", 32), Key: "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"}

// apple remembers what it gets.
type apple struct {
	*httptest.Server
	requests []*http.Request
	bodies   [][]byte
	answer   http.HandlerFunc
}

func newApple(t *testing.T) *apple {
	a := &apple{answer: func(http.ResponseWriter, *http.Request) {}}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		a.requests, a.bodies = append(a.requests, r), append(a.bodies, body)
		a.answer(w, r)
	}))
	t.Cleanup(a.Close)
	return a
}

// read does what the app does with the newest message.
func (a *apple) read(t *testing.T) (outside map[string]any, inside map[string]string) {
	t.Helper()
	json.Unmarshal(a.bodies[len(a.bodies)-1], &outside)
	block, _ := aes.NewCipher([]byte(iphone.Key))
	gcm, _ := cipher.NewGCM(block)
	secret, _ := base64.StdEncoding.DecodeString(outside["ciphertext"].(string))
	plain, err := gcm.Open(nil, []byte(outside["iv"].(string)), secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(plain, &inside)
	return outside, inside
}

var lodash = push.Message{ID: "abc", Title: "Review: lodash", Body: "4.17.21 – „neu“ <b> & co", URL: "https://pr"}

func TestSend(t *testing.T) {
	a := newApple(t)
	b := New(a.URL)
	if err := b.Send(t.Context(), iphone, lodash); err != nil {
		t.Fatal(err)
	}
	out, in := a.read(t)
	r := a.requests[0]
	if r.URL.Path != "/3/device/"+iphone.Address || r.Header.Get("apns-topic") != "me.fin.bark" || r.Header.Get("apns-collapse-id") != "abc" || r.Header.Get("apns-push-type") != "alert" {
		t.Errorf("Apple gets %s %v", r.URL.Path, r.Header)
	}
	if out["id"] != "abc" || len(out) != 4 || strings.Contains(string(a.bodies[0]), "lodash") || !strings.Contains(string(a.bodies[0]), `"mutable-content":1`) {
		t.Errorf("on the way everyone can read %s", a.bodies[0])
	}
	if in["title"] != lodash.Title || in["body"] != lodash.Body || in["url"] != lodash.URL || in["level"] != "passive" {
		t.Errorf("the device reads %v", in)
	}
	// The same message again must not look the same: in GCM, an iv that comes
	// twice gives the texts away.
	if err := b.Send(t.Context(), iphone, lodash); err != nil {
		t.Fatal(err)
	}
	if again, _ := a.read(t); again["iv"] == out["iv"] || again["ciphertext"] == out["ciphertext"] {
		t.Error("two messages have the same iv")
	}
	if a.requests[1].Header.Get("Authorization") != r.Header.Get("Authorization") {
		t.Error("Apple refuses who shows a new pass with each message")
	}
}

func TestSendTooMuch(t *testing.T) {
	a := newApple(t)
	for name, m := range map[string]push.Message{
		"text":    {ID: "abc", Title: "Question", Body: strings.Repeat("ü<\n", 2000), URL: "https://pr"},
		"address": {ID: "abc", Title: "Question", Body: strings.Repeat("why? ", 100), URL: "https://" + strings.Repeat("x", 5000)},
	} {
		if err := New(a.URL).Send(t.Context(), iphone, m); err != nil {
			t.Fatal(err)
		}
		size := len(a.bodies[len(a.bodies)-1])
		_, in := a.read(t)
		if size > most || in["title"] != "Question" || len(in["body"]) < 400 {
			t.Errorf("a long %s: %d bytes, title %q and %d bytes of text", name, size, in["title"], len(in["body"]))
		}
	}
}

func TestSendErrors(t *testing.T) {
	a := newApple(t)
	b := New(a.URL)
	for _, tc := range []struct {
		code          int
		reason        string
		refused, gone bool
	}{
		{400, "BadDeviceToken", false, true},
		{410, "Unregistered", false, true},
		{400, "PayloadTooLarge", true, false},
		{403, "ExpiredProviderToken", false, false},
		{429, "TooManyRequests", false, false},
		{503, "Shutdown", false, false},
		{302, "", true, false},
	} {
		a.answer = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(tc.code)
			fmt.Fprintf(w, `{"reason":%q}`, tc.reason)
		}
		err := b.Send(t.Context(), iphone, lodash)
		if err == nil || errors.Is(err, push.ErrRefused) != tc.refused || errors.Is(err, push.ErrGone) != tc.gone || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%d %s: %v", tc.code, tc.reason, err)
		}
		if fresh := b.pass.text == ""; fresh != (tc.code == 403) {
			t.Errorf("%d %s: needs a new pass: %t", tc.code, tc.reason, fresh)
		}
	}
	// What an answer says beyond a reason is not passed on.
	a.answer = func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"reason":"no `+r.URL.Path+`"}`, http.StatusBadRequest)
	}
	if err := b.Send(t.Context(), iphone, lodash); err == nil || strings.Contains(err.Error(), iphone.Address) {
		t.Errorf("the address is in %v", err)
	}
	a.Close()
	if err := b.Send(t.Context(), iphone, lodash); err == nil || errors.Is(err, push.ErrRefused) || strings.Contains(err.Error(), iphone.Address) {
		t.Errorf("Apple is away: %v", err)
	}
}

func TestPass(t *testing.T) {
	b, now := New(Apple), time.Now()
	first, err := b.shown(now)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := b.shown(now.Add(30 * time.Minute)); again != first {
		t.Error("a new one after half an hour")
	}
	if later, _ := b.shown(now.Add(50 * time.Minute)); later == first {
		t.Error("the same one after 50 minutes")
	}
	text, signature, _ := cutLast(first)
	parts := strings.Split(text, ".")
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if want := fmt.Sprintf(`{"iss":"5U8LBRXG3A","iat":%d}`, now.Unix()); string(claims) != want {
		t.Errorf("it says %s, want %s", claims, want)
	}
	block, _ := pem.Decode([]byte(appKey))
	key, _ := x509.ParsePKCS8PrivateKey(block.Bytes)
	hash := sha256.Sum256([]byte(text))
	raw, _ := base64.RawURLEncoding.DecodeString(signature)
	if len(raw) != 64 || !ecdsa.Verify(&key.(*ecdsa.PrivateKey).PublicKey, hash[:], new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:])) {
		t.Error("the signature is wrong")
	}
}

func cutLast(s string) (before, after string, ok bool) {
	i := strings.LastIndex(s, ".")
	return s[:i], s[i+1:], i >= 0
}

type devices map[string]string

func (d devices) Knows(_ context.Context, code string) error {
	if code != "code" {
		return push.ErrUnknown
	}
	return nil
}

func (d devices) Register(_ context.Context, code, address string) error {
	switch code {
	case "code":
		d[code] = address
		return nil
	case "broken":
		return errors.New("disk full")
	}
	return push.ErrUnknown
}

// TestApp does what the app does after a tap on the link.
func TestApp(t *testing.T) {
	known := devices{}
	server := httptest.NewServer(App(known, slog.New(slog.DiscardHandler)))
	defer server.Close()
	setup := New(Apple).Setup(server.URL, iphone)
	link, err := url.Parse(setup.Link)
	if err != nil || link.Scheme != "bark" || link.Host != "addServer" {
		t.Fatalf("the link is %q", setup.Link)
	}
	address := link.Query().Get("address")
	if address != setup.Address || setup.Key != iphone.Key {
		t.Errorf("got %+v", setup)
	}
	get := func(to string) (code int, answer struct {
		Code int
		Data struct{ Key string }
	}) {
		t.Helper()
		r, err := http.Get(to)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		json.NewDecoder(r.Body).Decode(&answer)
		return r.StatusCode, answer
	}
	if code, answer := get(address + "/ping"); code != 200 || answer.Code != 200 {
		t.Errorf("ping: %d %+v", code, answer)
	}
	ask := "/register?key=&device_type=ios&devicetoken="
	// Without a key in the answer, the app believes that it did not work.
	if code, answer := get(address + ask + iphone.Address); code != 200 || answer.Code != 200 || answer.Data.Key == "" || known["code"] != iphone.Address {
		t.Errorf("register: %d %+v, and it is known by %q", code, answer, known["code"])
	}
	other := strings.Repeat("b2", 32)
	for path, want := range map[string]int{
		"/code/register":       400,
		"/code" + ask + "../x": 400,
		"/code" + strings.Replace(ask, "ios", "watchos", 1) + other: 400,
		"/guess" + ask + other:  404,
		"/guess/ping":           404,
		"/broken" + ask + other: 500,
	} {
		if code, answer := get(server.URL + push.AppPath + strings.TrimPrefix(path, "/")); code != want || answer.Code != want {
			t.Errorf("%s: got %d %+v, want %d", path, code, answer, want)
		}
	}
	if len(known) != 1 || known["code"] != iphone.Address {
		t.Errorf("the devices are %v", known)
	}
}

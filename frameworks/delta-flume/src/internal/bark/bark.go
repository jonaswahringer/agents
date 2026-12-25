// Package bark sends messages with Bark, a push service for Apple devices with
// a server that everyone can run themselves: https://bark.day.app
//
// Its server and Apple's pass a message on without being able to read it. They
// see only its ID, its size and which device it goes to.
package bark

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

// Settings is what the user enters in the app under Push Encryption, next to
// the device's key.
const Settings = "algorithm AES256, mode GCM, padding noPadding"

// Bark is push.Service.
type Bark struct{ http http.Client }

// New returns a Bark that follows no redirect: a message is for one server.
func New() *Bark {
	return &Bark{http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// where is a device's address, taken apart.
type where struct {
	server, user, password, device string
}

// errAddress leaves the address out, because it is a secret.
var errAddress = fmt.Errorf("%w; copy it from the Bark app, such as https://<server>/<device key>, with <user>:<password>@ in front of the server if it wants a login", push.ErrAddress)

func parse(address string) (w where, err error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return w, errAddress
	}
	// The app shows examples that go on after the key.
	w.device, _, _ = strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if w.device == "" {
		return w, errAddress
	}
	w.server, w.user = u.Scheme+"://"+u.Host, u.User.Username()
	w.password, _ = u.User.Password()
	return w, nil
}

// Check is push.Service's.
func (*Bark) Check(address string) error {
	_, err := parse(address)
	return err
}

// Send is push.Service's.
func (b *Bark) Send(ctx context.Context, to push.Device, m push.Message) error {
	w, err := parse(to.Address)
	if err != nil {
		return err
	}
	text := map[string]string{"id": m.ID, "title": m.Title, "body": m.Body, "group": "delta-flume", "level": "active"}
	if m.URL != "" {
		text["url"] = m.URL
	}
	if !m.Loud {
		text["level"] = "passive" // no sound, and the screen stays dark
	}
	secret, iv, err := encrypt(to.Key, text)
	if err != nil {
		return err
	}
	// The ID is needed outside, too: Apple replaces the older message by it.
	body, err := json.Marshal(map[string]string{"device_key": w.device, "id": m.ID, "ciphertext": secret, "iv": iv})
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, w.server+"/push", bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	if w.user != "" {
		r.SetBasicAuth(w.user, w.password)
	}
	answer, err := b.http.Do(r)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode == http.StatusOK {
		return nil
	}
	var why struct{ Message string }
	json.NewDecoder(io.LimitReader(answer.Body, 1<<16)).Decode(&why)
	return fmt.Errorf("the Bark server answered %s %s", answer.Status, why.Message)
}

// encrypt does what the app undoes: AES-256 in GCM mode, with the characters of
// the key and of the iv taken as bytes.
func encrypt(key string, text map[string]string) (secret, iv string, err error) {
	plain, err := json.Marshal(text)
	if err != nil {
		return "", "", err
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", err
	}
	iv = rand.Text()[:gcm.NonceSize()]
	return base64.StdEncoding.EncodeToString(gcm.Seal(nil, []byte(iv), plain, nil)), iv, nil
}

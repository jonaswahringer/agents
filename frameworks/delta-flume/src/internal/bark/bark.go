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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/network"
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
	// server is where it takes messages, without the login.
	server, user, password, device string
}

// errAddress leaves the address out, because it is a secret.
var errAddress = fmt.Errorf("%w; copy it from the Bark app, such as https://<server>/<device key>, with <user>:<password>@ in front of the server if it wants a login", push.ErrAddress)

var errOpen = fmt.Errorf("%w; over the internet it has to be https, because the address is a secret", push.ErrAddress)

func parse(address string) (w where, err error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return w, errAddress
	}
	if u.Scheme == "http" && !network.PrivateHost(u.Hostname()) {
		return w, errOpen
	}
	// A server can be under a path of its own.
	path := strings.TrimSuffix(u.Path, "/")
	key := strings.LastIndex(path, "/") + 1
	w.device = path[key:]
	if w.device == "" {
		return w, errAddress
	}
	base := url.URL{Scheme: u.Scheme, Host: u.Host, Path: path[:key]}
	w.server, w.user = strings.TrimSuffix(base.String(), "/"), u.User.Username()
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
	body, err := pack(w.device, to.Key, m)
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
	// What the server or the network say can have the address in it, or the
	// device's key. So none of it is passed on.
	answer, err := b.http.Do(r)
	switch timeout := net.Error(nil); {
	case errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("the Bark server does not answer in time")
	case err != nil:
		return errors.New("cannot reach the Bark server")
	}
	answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: the Bark server answered %d %s", push.ErrRefused, answer.StatusCode, http.StatusText(answer.StatusCode))
	}
	return nil
}

// most is how long a message can be on its way. Apple takes 4096 bytes, and
// Bark's server puts something of its own around it.
const most = 3800

// pack is a message as it leaves this machine. When it is too long, the end of
// its text is left out.
func pack(device, key string, m push.Message) ([]byte, error) {
	text := map[string]string{"id": m.ID, "title": m.Title, "body": m.Body, "group": "delta-flume", "level": "active"}
	if len(m.URL) < most/3 {
		text["url"] = m.URL
	}
	if !m.Loud {
		text["level"] = "passive" // no sound, and the screen stays dark
	}
	for {
		secret, iv, err := encrypt(key, text)
		if err != nil {
			return nil, err
		}
		// The ID is needed outside, too: Apple replaces the older message by it.
		packed, err := json.Marshal(map[string]string{"device_key": device, "id": m.ID, "ciphertext": secret, "iv": iv})
		if err != nil || len(packed) <= most || text["body"] == "" {
			return packed, err
		}
		body := strings.TrimSuffix(text["body"], "…")
		if len(body) < 100 {
			text["body"] = ""
			continue
		}
		text["body"] = strings.ToValidUTF8(body[:len(body)*3/4], "") + "…"
	}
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

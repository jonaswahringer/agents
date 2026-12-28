// Package bark sends messages with Bark, an app for iPhone, iPad and Mac:
// https://bark.day.app
//
// It does the work of a Bark server, so there is none to run: the app registers
// here, and the messages go straight to Apple. Apple cannot read them. It sees
// only their ID, their size and which device they go to.
package bark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

// Apple is where Apple takes messages for the devices it makes.
const Apple = "https://api.push.apple.com"

// Bark is push.Service.
type Bark struct {
	host string
	http http.Client

	mu   sync.Mutex
	pass pass
}

// New returns a Bark that hands its messages to a host, which is Apple. It
// follows no redirect: a message is for one server.
func New(host string) *Bark {
	return &Bark{host: host, http: http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Setup is push.Service's.
func (*Bark) Setup(server string, d push.Device) push.Setup {
	address := server + push.AppPath + d.Code
	return push.Setup{
		App: "Bark", Get: "https://apps.apple.com/app/id1403753865",
		Address: address, Link: "bark://addServer?address=" + url.QueryEscape(address),
		Where:    "Encryption Settings",
		Settings: []push.Setting{{Name: "Algorithm", Value: "AES256"}, {Name: "Mode", Value: "GCM"}, {Name: "Padding", Value: "noPadding"}},
		Key:      d.Key,
	}
}

// Send is push.Service's.
func (b *Bark) Send(ctx context.Context, to push.Device, m push.Message) error {
	body, err := pack(to.Key, m)
	if err != nil {
		return err
	}
	pass, err := b.shown(time.Now())
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, b.host+"/3/device/"+to.Address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range map[string]string{
		"Authorization":    "bearer " + pass,
		"Apns-Topic":       "me.fin.bark",
		"Apns-Push-Type":   "alert",
		"Apns-Collapse-Id": m.ID, // takes the place of the older message with this ID
		"Apns-Expiration":  fmt.Sprint(time.Now().Add(24 * time.Hour).Unix()),
	} {
		r.Header.Set(name, value)
	}
	// An error can have the device's address in it, so none is passed on.
	answer, err := b.http.Do(r)
	switch timeout := net.Error(nil); {
	case errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("Apple's push service does not answer in time")
	case err != nil:
		return errors.New("cannot reach Apple's push service")
	}
	defer answer.Body.Close()
	if answer.StatusCode == http.StatusOK {
		return nil
	}
	return b.refused(answer)
}

var reasonRE = regexp.MustCompile(`^[A-Za-z]{1,60}$`)

// refused is what Apple's answer means:
// https://developer.apple.com/documentation/usernotifications/handling-notification-responses-from-apns
func (b *Bark) refused(answer *http.Response) error {
	var said struct{ Reason string }
	json.NewDecoder(http.MaxBytesReader(nil, answer.Body, 1<<12)).Decode(&said)
	if !reasonRE.MatchString(said.Reason) {
		said.Reason = http.StatusText(answer.StatusCode)
	}
	err := fmt.Errorf("Apple's push service answered %d %s", answer.StatusCode, said.Reason)
	switch {
	case answer.StatusCode == http.StatusGone, said.Reason == "BadDeviceToken":
		return fmt.Errorf("%w: %w", push.ErrGone, err)
	case answer.StatusCode == http.StatusForbidden:
		b.mu.Lock()
		b.pass = pass{} // it can be too old
		b.mu.Unlock()
		return err
	case answer.StatusCode == http.StatusTooManyRequests, answer.StatusCode >= 500:
		return err
	}
	return fmt.Errorf("%w: %w", push.ErrRefused, err)
}

// most is how long a message can be on its way, in bytes. Apple says so.
const most = 4096

// pack is a message as it leaves this machine. When it is too long, the end of
// its text is left out.
func pack(key string, m push.Message) ([]byte, error) {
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
		packed, err := json.Marshal(map[string]any{
			"aps": map[string]any{
				// The app puts the message in place of this one. Apple wants a text.
				"alert":           map[string]string{"body": "Something waits for you."},
				"mutable-content": 1, // lets the app do so
				"category":        "myNotificationCategory",
				"sound":           "1107",
			},
			"id": m.ID, "ciphertext": secret, "iv": iv,
		})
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

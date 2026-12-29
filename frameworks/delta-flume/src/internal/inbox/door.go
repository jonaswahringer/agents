package inbox

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

// A browser gets in with an invite: a link that works once and for a short
// time. In exchange it gets a cookie with a token of its own, which only the
// inbox takes. So no secret has to be typed on a phone. For a browser that has no
// invite, see asks.

// invites are the ones that nobody has used. A restart forgets them.
type invites struct {
	mu   sync.Mutex
	open map[string]invite // by the hash of its secret
}

type invite struct {
	name string // the token that the browser will get
	ends time.Time
}

// inviteLasts is how long an invite works.
const inviteLasts = 10 * time.Minute

// Invite is an address that lets a device's browser in, or "" when devices
// cannot reach the server.
func (i *Inbox) Invite(device string) string {
	if i.Address == "" {
		return ""
	}
	return i.Address + i.InvitePath(device)
}

// InvitePath is the part of an invite that comes after the server's address.
func (i *Inbox) InvitePath(device string) string {
	secret := rand.Text() // short, so a phone can scan it from a small code
	i.invites.add(secret, invite{browserOn(deviceOf(device)), i.Now().Add(inviteLasts)}, i.Now())
	return Path + "connect/" + secret
}

func (v *invites) add(secret string, one invite, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.open == nil {
		v.open = map[string]invite{}
	}
	for hash, old := range v.open {
		if now.After(old.ends) {
			delete(v.open, hash)
		}
	}
	v.open[access.Hash(secret)] = one
}

// find returns the name of an invite that still works, and use makes it the
// last time.
func (v *invites) find(secret string, now time.Time, use bool) (name string, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	hash := access.Hash(secret)
	one, ok := v.open[hash]
	if !ok || now.After(one.ends) {
		return "", false
	}
	if use {
		delete(v.open, hash)
	}
	return one.name, true
}

// A browser is called after its device, such as iphone-browser. One more on the
// same device is iphone-browser-2.
var suffixRE = regexp.MustCompile("-browser(-[0-9]+)?$")

func browserOn(device string) string { return device[:min(len(device), 50)] + "-browser" }

// deviceOf is the name of the device that a browser is on.
func deviceOf(browser string) string { return suffixRE.ReplaceAllString(browser, "") }

type message struct{ Title, Text string }

var usedUp = message{"This link no longer works", "It works once, and for ten minutes. Make a new one, for example with: delta-flume inbox --name iphone"}

// askIn shows a button. Opening the link must not use it up, because apps open
// links to show a preview.
func (i *Inbox) askIn(w http.ResponseWriter, r *http.Request) {
	name, ok := i.invites.find(r.PathValue("secret"), i.Now(), false)
	if !ok {
		i.render(w, http.StatusGone, "message", usedUp)
		return
	}
	page := struct {
		Name string
		Code *code
	}{Name: name}
	if i.Address != "" {
		page.Code = draw(i.Address + r.URL.Path)
	}
	i.render(w, http.StatusOK, "connect", page)
}

// code is an address as a picture that a phone can scan.
type code struct {
	Size int
	// Path has a small square for each dark point, in the words of SVG.
	Path string
}

// draw returns nil for an address that does not fit.
func draw(address string) *code {
	c, err := qr.Encode(address, qr.M)
	if err != nil {
		return nil
	}
	const edge = 4 // the empty border that a code needs
	var path strings.Builder
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x+edge, y+edge)
			}
		}
	}
	return &code{c.Size + 2*edge, path.String()}
}

func (i *Inbox) letIn(w http.ResponseWriter, r *http.Request) {
	name, ok := i.invites.find(r.PathValue("secret"), i.Now(), true)
	if !ok {
		i.render(w, http.StatusGone, "message", usedUp)
		return
	}
	token, secret, err := access.New(name, access.Browser, i.Now())
	if err == nil {
		err = i.Store.AddToken(r.Context(), token)
	}
	if err != nil {
		i.fail(w, err)
		return
	}
	i.Log.Info("browser connected", "name", name)
	i.giveCookie(w, secret)
	// A new device most likely wants messages too. The page says how to go on
	// without them.
	next := Path
	if setup, err := i.Messages.Setup(r.Context(), deviceOf(name)); errors.Is(err, push.ErrUnknown) || err == nil && !(setup.Connected && setup.Tested) {
		next = messagesPath
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

const (
	cookie = "delta_flume_inbox"
	// keepsDays is the longest that browsers keep a cookie.
	keepsDays = 400
)

func (i *Inbox) giveCookie(w http.ResponseWriter, secret string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookie, Value: secret, Path: Path, MaxAge: keepsDays * 24 * 60 * 60,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(i.Address, "https://"),
	})
}

// shown is the secret that a browser sends, or "".
func shown(r *http.Request) string {
	c, err := r.Cookie(cookie)
	if err != nil || !access.IsSecretOf(access.Browser, c.Value) {
		return ""
	}
	return c.Value
}

// caller is the token of the browser, or access.ErrUnknown when it was not let
// in.
func (i *Inbox) caller(r *http.Request) (access.Token, error) {
	secret := shown(r)
	if secret == "" {
		return access.Token{}, access.ErrUnknown
	}
	token, err := i.Store.Token(r.Context(), access.Hash(secret))
	if err == nil && token.Kind != access.Browser {
		err = access.ErrUnknown
	}
	return token, err
}

// known lets only a browser through that was let in, and says which one it is.
func (i *Inbox) known(next func(w http.ResponseWriter, r *http.Request, by string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := i.caller(r)
		if errors.Is(err, access.ErrUnknown) {
			i.stranger(w, r)
			return
		}
		if err != nil {
			i.fail(w, err)
			return
		}
		next(w, r, token.Name)
	}
}

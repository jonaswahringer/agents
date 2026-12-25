package inbox

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

// A browser gets in with an invite: a link that works once and for a short
// time. In exchange it gets a cookie with a token of its own, which only the
// inbox takes. So no secret has to be typed on a phone.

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
	const suffix = "-browser"
	name := strings.TrimSuffix(device, suffix)
	secret := rand.Text() + rand.Text()
	i.invites.add(secret, invite{name[:min(len(name), 50)] + suffix, i.Now().Add(inviteLasts)}, i.Now())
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

type message struct{ Title, Text string }

var (
	usedUp   = message{"This link no longer works", "It works once, and for ten minutes. Make a new one with: delta-flume inbox"}
	notLetIn = message{"This browser is not connected", "On a computer that is, run: delta-flume inbox. For a phone, run: delta-flume push test, and tap the message."}
)

// askIn shows a button. Opening the link must not use it up, because apps open
// links to show a preview.
func (i *Inbox) askIn(w http.ResponseWriter, r *http.Request) {
	name, ok := i.invites.find(r.PathValue("secret"), i.Now(), false)
	if !ok {
		i.render(w, http.StatusGone, "message", usedUp)
		return
	}
	i.render(w, http.StatusOK, "connect", name)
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
	http.SetCookie(w, &http.Cookie{
		Name: cookie, Value: secret, Path: Path, MaxAge: keepsDays * 24 * 60 * 60,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(i.Address, "https://"),
	})
	http.Redirect(w, r, Path, http.StatusSeeOther)
}

const (
	cookie = "delta_flume_inbox"
	// keepsDays is the longest that browsers keep a cookie.
	keepsDays = 400
)

// known lets only a browser through that was let in, and says which one it is.
func (i *Inbox) known(next func(w http.ResponseWriter, r *http.Request, by string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shown, err := r.Cookie(cookie)
		if err != nil || !access.IsSecretOf(access.Browser, shown.Value) {
			i.render(w, http.StatusUnauthorized, "message", notLetIn)
			return
		}
		token, err := i.Store.Token(r.Context(), access.Hash(shown.Value))
		if errors.Is(err, access.ErrUnknown) || err == nil && token.Kind != access.Browser {
			i.render(w, http.StatusUnauthorized, "message", notLetIn)
			return
		}
		if err != nil {
			i.fail(w, err)
			return
		}
		next(w, r, token.Name)
	}
}

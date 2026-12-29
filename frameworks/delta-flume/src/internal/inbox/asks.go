package inbox

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
)

// A browser without an invite can ask to be let in. It gets its token at once,
// but the server saves that only when the user enters the code that the browser
// shows into one that is connected. The user enters it instead of saying yes,
// because anything that reaches the server can ask.

// asks are the ones that wait for that. A restart forgets them.
type asks struct {
	mu   sync.Mutex
	open []ask // the oldest first
}

type ask struct {
	code  string
	token access.Token // without the name that the user will choose
	ends  time.Time
}

const (
	askLasts = 10 * time.Minute
	// maxAsks is how many can wait. The oldest makes room for a new one.
	maxAsks = 10
)

// current drops what is over. The caller holds the lock.
func (a *asks) current(now time.Time) []ask {
	a.open = slices.DeleteFunc(a.open, func(one ask) bool { return now.After(one.ends) })
	return a.open
}

func (a *asks) add(token access.Token, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	open := a.current(now)
	if len(open) == maxAsks {
		open = slices.Delete(open, 0, 1)
	}
	code := newCode()
	for slices.ContainsFunc(open, func(one ask) bool { return one.code == code }) {
		code = newCode()
	}
	a.open = append(open, ask{code, token, now.Add(askLasts)})
}

func newCode() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000)) // never fails
	return fmt.Sprintf("%06d", n)
}

// any reports whether a browser waits.
func (a *asks) any(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.current(now)) > 0
}

// code is what the browser with this token has to show, or "".
func (a *asks) code(hash string, now time.Time) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, one := range a.current(now) {
		if one.token.Hash == hash {
			return one.code
		}
	}
	return ""
}

// take returns the token that belongs to a code, once.
func (a *asks) take(code string, now time.Time) (token access.Token, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := slices.IndexFunc(a.current(now), func(one ask) bool { return one.code == code })
	if n < 0 {
		return token, false
	}
	token = a.open[n].token
	a.open = slices.Delete(a.open, n, n+1)
	return token, true
}

// stranger is what a browser sees that is not connected.
func (i *Inbox) stranger(w http.ResponseWriter, r *http.Request) {
	if code := i.asks.code(access.Hash(shown(r)), i.Now()); code != "" {
		i.render(w, http.StatusUnauthorized, "asking", code[:3]+" "+code[3:])
		return
	}
	i.render(w, http.StatusUnauthorized, "stranger", nil)
}

func (i *Inbox) ask(w http.ResponseWriter, r *http.Request) {
	_, err := i.caller(r)
	if err != nil && !errors.Is(err, access.ErrUnknown) {
		i.fail(w, err)
		return
	}
	// A second tap must not take away what the browser already has.
	if err != nil && i.asks.code(access.Hash(shown(r)), i.Now()) == "" {
		token, secret, err := access.New("asking", access.Browser, i.Now())
		if err != nil {
			i.fail(w, err)
			return
		}
		i.asks.add(token, i.Now())
		i.giveCookie(w, secret)
	}
	http.Redirect(w, r, Path, http.StatusSeeOther)
}

// approve lets in the browser whose code the user has entered. It is on the
// user's own device unless they name another one.
func (i *Inbox) approve(w http.ResponseWriter, r *http.Request, by string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	device := deviceOf(strings.ToLower(strings.TrimSpace(r.PostFormValue("device"))))
	if device == "" {
		device = deviceOf(by)
	}
	if err := access.CheckName(device); err != nil {
		i.show(w, r, http.StatusBadRequest, notice{Text: err.Error()})
		return
	}
	name, err := i.freeName(r, device)
	if err != nil {
		i.fail(w, err)
		return
	}
	token, ok := i.asks.take(strings.Join(strings.Fields(r.PostFormValue("code")), ""), i.Now())
	if !ok {
		i.show(w, r, http.StatusNotFound, notice{Text: "No browser shows this code now. Look at it again: a code works for ten minutes."})
		return
	}
	token.Name, token.CreatedAt = name, i.Now()
	if err := i.Store.AddToken(r.Context(), token); err != nil {
		i.fail(w, err)
		return
	}
	i.Log.Info("browser connected", "name", name, "by", by)
	http.Redirect(w, r, Path+"?connected", http.StatusSeeOther)
}

// freeName is a name for one more browser on a device, so it takes no other
// one's place.
func (i *Inbox) freeName(r *http.Request, device string) (string, error) {
	tokens, err := i.Store.Tokens(r.Context())
	first := browserOn(device)
	name := first
	for n := 2; slices.ContainsFunc(tokens, func(t access.Token) bool { return t.Name == name }); n++ {
		name = fmt.Sprintf("%s-%d", first, n)
	}
	return name, err
}

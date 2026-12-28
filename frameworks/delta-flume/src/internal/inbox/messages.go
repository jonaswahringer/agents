package inbox

import (
	"errors"
	"html/template"
	"net/http"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

// A device gets messages through an app on it. The page for that is opened on
// the device itself, so nothing has to be carried over from another one.

const messagesPath = Path + "messages"

type messagesPage struct {
	Device string
	// Problem says what did not work, and Sent that a test is on its way.
	Problem string
	Sent    bool
	// Setup is nil until the user has asked for it.
	Setup *push.Setup
}

// Link opens the app. The template lets no unusual address through otherwise,
// and this one is made by the server.
func (p messagesPage) Link() template.URL { return template.URL(p.Setup.Link) }

func (i *Inbox) messages(w http.ResponseWriter, r *http.Request, by string) {
	i.showMessages(w, r, http.StatusOK, messagesPage{Device: deviceOf(by), Sent: r.URL.Query().Has("sent")})
}

func (i *Inbox) addMessages(w http.ResponseWriter, r *http.Request, by string) {
	switch err := i.Messages.Add(r.Context(), deviceOf(by)); {
	case errors.Is(err, push.ErrAway):
		i.showMessages(w, r, http.StatusConflict, messagesPage{Device: deviceOf(by), Problem: err.Error()})
	case err != nil:
		i.fail(w, err)
	default:
		http.Redirect(w, r, messagesPath, http.StatusSeeOther)
	}
}

func (i *Inbox) testMessages(w http.ResponseWriter, r *http.Request, by string) {
	device := deviceOf(by)
	if err := i.Messages.Test(r.Context(), device); err != nil {
		i.Log.Warn("a test did not get there", "device", device, "error", err)
		i.showMessages(w, r, http.StatusBadGateway, messagesPage{Device: device, Problem: err.Error()})
		return
	}
	http.Redirect(w, r, messagesPath+"?sent", http.StatusSeeOther)
}

func (i *Inbox) stopMessages(w http.ResponseWriter, r *http.Request, by string) {
	if err := i.Messages.Remove(r.Context(), deviceOf(by)); err != nil && !errors.Is(err, push.ErrUnknown) {
		i.fail(w, err)
		return
	}
	http.Redirect(w, r, messagesPath, http.StatusSeeOther)
}

func (i *Inbox) showMessages(w http.ResponseWriter, r *http.Request, code int, page messagesPage) {
	switch setup, err := i.Messages.Setup(r.Context(), page.Device); {
	case err == nil:
		page.Setup = &setup
	case !errors.Is(err, push.ErrUnknown):
		i.fail(w, err)
		return
	}
	i.render(w, code, "messages", page)
}

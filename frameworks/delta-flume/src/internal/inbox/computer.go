package inbox

import (
	"errors"
	"net/http"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/join"
)

// A computer that wants to connect prints a link to a page here, on which the
// user lets it in. See package join.

// JoinPath is where the user decides on a computer's request.
func JoinPath(id string) string { return Path + "join/" + id }

func (i *Inbox) computer(w http.ResponseWriter, r *http.Request, _ string) {
	one, err := i.Joins.Find(r.PathValue("id"))
	if err != nil {
		i.notJoined(w, err)
		return
	}
	i.render(w, http.StatusOK, "computer", struct {
		join.Request
		Path string
	}{one, JoinPath(one.ID)})
}

func (i *Inbox) allow(w http.ResponseWriter, r *http.Request, by string) {
	one, err := i.Joins.Allow(r.Context(), r.PathValue("id"), by)
	if err != nil {
		i.notJoined(w, err)
		return
	}
	i.render(w, http.StatusOK, "message", message{one.Name + " is connected", "You can go on there, and close this page."})
}

func (i *Inbox) refuse(w http.ResponseWriter, r *http.Request, by string) {
	one, err := i.Joins.Refuse(r.PathValue("id"), by)
	if err != nil {
		i.notJoined(w, err)
		return
	}
	i.render(w, http.StatusOK, "message", message{one.Name + " was refused", "It has no access. You can close this page."})
}

func (i *Inbox) notJoined(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, join.ErrEnded):
		i.render(w, http.StatusGone, "message", message{"This request has ended", "It was decided already, or ten minutes have passed. To ask again, run on the new computer: delta-flume connect"})
	case errors.Is(err, access.ErrTaken):
		i.render(w, http.StatusConflict, "message", message{"This name is taken by now", "Run it again on the new computer, and it gets another one: delta-flume connect"})
	default:
		i.fail(w, err)
	}
}

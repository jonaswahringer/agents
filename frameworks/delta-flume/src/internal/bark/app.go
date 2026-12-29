package bark

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/push"
)

// Devices learns where a device takes messages. See push.Pusher.
type Devices interface {
	// Both fail with push.ErrUnknown when no device has the code.
	Knows(ctx context.Context, code string) error
	Register(ctx context.Context, code, address string) error
}

// An address at Apple is a long number, which the app calls a device token.
var addressRE = regexp.MustCompile(`^[0-9a-fA-F]{32,160}$`)

// App answers the app as a Bark server would. The app registers when a person
// adds the server, and again at every start, because Apple can give the device
// a new address.
func App(devices Devices, log *slog.Logger) http.Handler {
	// answer says how it went. The app wants a key for a new device, and shows
	// it in its examples. Nothing here uses it.
	answer := func(w http.ResponseWriter, err error, good string, data map[string]string) {
		switch {
		case errors.Is(err, push.ErrUnknown):
			say(w, http.StatusNotFound, "this address is not in use; turn on notifications in your inbox again", nil)
		case err != nil:
			log.Error("cannot answer the Bark app", "error", err)
			say(w, http.StatusInternalServerError, "the server cannot do that now", nil)
		default:
			say(w, http.StatusOK, good, data)
		}
	}
	register := func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<12)
		address := r.FormValue("devicetoken")
		if !addressRE.MatchString(address) {
			say(w, http.StatusBadRequest, "that is not a device token", nil)
			return
		}
		// A watch would take the place of its phone.
		if kind := r.FormValue("device_type"); kind != "" && kind != "ios" {
			say(w, http.StatusBadRequest, "only an iPhone, iPad or Mac can get messages", nil)
			return
		}
		answer(w, devices.Register(r.Context(), r.PathValue("code"), address), "success",
			map[string]string{"key": "delta-flume", "device_key": "delta-flume", "device_token": address})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+push.AppPath+"{code}/ping", func(w http.ResponseWriter, r *http.Request) {
		answer(w, devices.Knows(r.Context(), r.PathValue("code")), "pong", nil)
	})
	mux.HandleFunc("GET "+push.AppPath+"{code}/register", register)
	mux.HandleFunc("POST "+push.AppPath+"{code}/register", register)
	return mux
}

// say answers in the form the app knows.
func say(w http.ResponseWriter, code int, message string, data map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	answer := map[string]any{"code": code, "message": message, "timestamp": time.Now().Unix()}
	if data != nil {
		answer["data"] = data
	}
	json.NewEncoder(w).Encode(answer)
}

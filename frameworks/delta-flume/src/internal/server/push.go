package server

import (
	"net/http"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/api"
)

func (s *Server) pushDevices(_ http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	devices, err := s.Push.Store.Devices(r.Context())
	names := make([]string, len(devices)) // the rest is secret
	for i, d := range devices {
		names[i] = d.Name
	}
	return names, err
}

func (s *Server) removePushDevice(_ http.ResponseWriter, r *http.Request, caller access.Token) (any, error) {
	name := r.PathValue("name")
	if err := s.Push.Remove(r.Context(), name); err != nil {
		return nil, err
	}
	s.Log.Info("push device removed", "name", name, "by", caller.Name)
	return struct{}{}, nil
}

func (s *Server) testPush(w http.ResponseWriter, r *http.Request, _ access.Token) (any, error) {
	var in api.PushTested
	if err := read(w, r, &in); err != nil {
		return nil, err
	}
	return struct{}{}, s.Push.Test(r.Context(), in.Name)
}

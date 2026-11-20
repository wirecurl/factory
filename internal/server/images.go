package server

import (
	"net/http"

	"factory/internal/images"
)

// HostImage is one host's copy of the sandbox image.
type HostImage struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Connected bool         `json:"connected"`
	Sync      *images.Sync `json:"sync,omitempty"`
}

func (s *Server) getImages(w http.ResponseWriter, r *http.Request) {
	if s.Images == nil {
		fail(w, http.StatusNotFound, "this server does not hand out images")
		return
	}
	hosts := []HostImage{}
	for _, h := range s.Fleet.Hosts() {
		if h.Removed != nil {
			continue
		}
		hi := HostImage{ID: h.ID, Name: h.Name, Connected: h.Connected}
		if h.Info != nil {
			hi.Sync = h.Info.ImageSync
		}
		hosts = append(hosts, hi)
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": s.Images.State(r.Context()), "hosts": hosts})
}

func (s *Server) buildImage(w http.ResponseWriter, r *http.Request) {
	if s.Images == nil {
		fail(w, http.StatusNotFound, "this server does not hand out images")
		return
	}
	if err := s.Images.StartBuild(); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	s.getImages(w, r)
}

// syncHostImage asks a host to check its image now.
func (s *Server) syncHostImage(w http.ResponseWriter, r *http.Request) {
	if err := s.Fleet.Client(r.PathValue("id")).SyncImage(r.Context()); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

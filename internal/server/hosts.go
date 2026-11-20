package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"factory/internal/fleet"
)

func (s *Server) getServer(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"info": s.Info, "config": s.Config.Get()})
}

func (s *Server) listHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Fleet.Hosts())
}

func (s *Server) hostLog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Fleet.Log(r.URL.Query().Get("host")))
}

// HostsSnapshot is one frame of the live host view.
type HostsSnapshot struct {
	Time  time.Time         `json:"time"`
	Hosts []fleet.HostView  `json:"hosts"`
	Log   []fleet.LinkEvent `json:"log"`
}

// streamHosts sends the state of every host and its connections once a
// second, as server-sent events, so the interface shows them live.
func (s *Server) streamHosts(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		log := s.Fleet.Log("")
		if len(log) > 200 {
			log = log[len(log)-200:]
		}
		b, _ := json.Marshal(HostsSnapshot{Time: time.Now().UTC(), Hosts: s.Fleet.Hosts(), Log: log})
		if _, err := w.Write(append(append([]byte("data: "), b...), '\n', '\n')); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-s.Ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Fleet.Tokens())
}

// newToken makes a join command for a new host.
func (s *Server) newToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil && err != io.EOF {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	name := strings.TrimSpace(body.Name)
	token, t, err := s.Fleet.NewToken(name)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":   t,
		"command": s.Fleet.JoinCommand(s.Config.Get().LinkPublic, token, name),
		"server":  s.Config.Get().LinkPublic,
	})
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	s.Fleet.RevokeToken(r.PathValue("hash"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeHost(w http.ResponseWriter, r *http.Request) {
	why := r.URL.Query().Get("why")
	if why == "" {
		why = "removed in the web interface"
	}
	if err := s.Fleet.Remove(r.PathValue("id"), why); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

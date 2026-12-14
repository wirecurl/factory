package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"factory/internal/egress"
	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/vault"
)

// maxMCPBody bounds a list of MCP servers with their headers.
const maxMCPBody = 256 << 10

// checkMCP checks the MCP servers a caller gives a run.
func (s *Server) checkMCP(list []vault.MCPServer) ([]vault.MCPServer, error) {
	if s.Vault == nil {
		return nil, errors.New("this server keeps no credentials, so it cannot keep the headers of MCP servers")
	}
	return egress.CheckMCPServers(list)
}

// mcpView is what the API shows of a run's MCP servers: names and
// addresses, never headers.
func mcpView(list []vault.MCPServer) []host.MCPServer {
	if len(list) == 0 {
		return nil
	}
	out := make([]host.MCPServer, len(list))
	for i, m := range list {
		out[i] = host.MCPServer{Name: m.Name, URL: m.URL}
	}
	return out
}

// runMCP is the run's MCP servers as its host keeps them.
func (s *Server) runMCP(runID string) []host.MCPServer {
	if s.Vault == nil {
		return nil
	}
	return mcpView(s.Vault.RunMCP(runID))
}

// putMCP replaces a run's MCP servers, as when its caller rotates a token:
// the egress uses new headers from the next request on, and the worker gets
// a new or removed server with its next session. Only the run's owner and
// admins may.
func (s *Server) putMCP(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var list []vault.MCPServer
	if err := json.NewDecoder(io.LimitReader(r.Body, maxMCPBody)).Decode(&list); err != nil {
		fail(w, http.StatusBadRequest, `body must be a JSON list of {"name", "url", "headers"}`)
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	if !s.ownerOrAdmin(r, run) {
		fail(w, http.StatusForbidden, "only the run's owner and admins decide which MCP servers it has")
		return
	}
	if run.State == host.StateExpired {
		fail(w, http.StatusConflict, "the run's work state is gone; it needs no MCP servers any more")
		return
	}
	if list, err = s.checkMCP(list); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Vault.SetRunMCP(id, list); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	view := mcpView(list)
	if view == nil {
		view = []host.MCPServer{}
	}
	// The headers count already; the host keeps the list for the worker's
	// next session and records the change. Should it not answer, it gets the
	// list with the run's next message.
	change := event.MCPChange{Servers: view, By: by}
	base := s.Ctx
	if base == nil {
		base = context.Background()
	}
	go func() {
		ctx, cancel := context.WithTimeout(base, 30*time.Second)
		defer cancel()
		if err := s.Fleet.SetMCP(ctx, id, change); err != nil {
			log.Printf("run %s: telling its host about its MCP servers: %v", id, err)
		}
	}()
	writeJSON(w, http.StatusOK, view)
}

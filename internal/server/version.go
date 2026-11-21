package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"
	"sync"
)

// HeaderBuild names the build of the web interface this server embeds. A
// page that was loaded from another build sees it change on its next API
// call and can offer to reload, since a single-page app never fetches its
// own code again by itself.
const HeaderBuild = "X-Factory-Build"

// buildOf is a short hash of the interface's index.html, which names every
// asset by the hash of its content: it changes exactly when the interface
// does. Without a built interface it is "".
func buildOf(ui fs.FS) string {
	b, err := fs.ReadFile(ui, "index.html")
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

var uiBuild = sync.OnceValue(func() string { return buildOf(uiFS) })

// withBuild tells every API answer which interface build the server has.
func withBuild(build string, next http.Handler) http.Handler {
	if build == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set(HeaderBuild, build)
		}
		next.ServeHTTP(w, r)
	})
}

// getVersion answers which Factory this is.
func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	version := s.Info.Version
	if version == "" {
		version = "dev"
	}
	writeJSON(w, http.StatusOK, map[string]string{"version": version, "build": uiBuild()})
}

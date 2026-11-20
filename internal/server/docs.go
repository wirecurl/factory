package server

import (
	"bytes"
	"embed"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// The documentation website, built from docs/ with base /docs/ (make ui).
//
//go:embed all:docs
var docsFiles embed.FS

var docsFS = func() fs.FS { sub, _ := fs.Sub(docsFiles, "docs/dist"); return sub }()

// serveDocs serves the documentation under /docs/. Its pages have clean
// addresses: /docs/use/runs is use/runs.html.
func serveDocs(w http.ResponseWriter, r *http.Request) {
	name := strings.Trim(path.Clean(strings.TrimPrefix(r.URL.Path, "/docs")), "/")
	candidates := []string{name, name + ".html", path.Join(name, "index.html")}
	if name == "" {
		candidates = []string{"index.html"}
	}
	status := http.StatusOK
	var b []byte
	var found string
	for _, c := range candidates {
		if st, err := fs.Stat(docsFS, c); err == nil && !st.IsDir() {
			b, _ = fs.ReadFile(docsFS, c)
			found = c
			break
		}
	}
	if found == "" {
		var err error
		if b, err = fs.ReadFile(docsFS, "404.html"); err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "The documentation is not part of this build. Build it with `make ui`, then rebuild factory.\n")
			return
		}
		found, status = "404.html", http.StatusNotFound
	}
	if strings.HasPrefix(found, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(b)
		return
	}
	http.ServeContent(w, r, found, time.Time{}, bytes.NewReader(b))
}

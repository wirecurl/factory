// Package server exposes the host over HTTP: a JSON API, an event stream per
// run, and a small page to watch and drive runs. The page uses only this API.
//
// There is no authentication yet. Bind it to localhost.
package server

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/host"
)

// The web interface is built from web/ into ui/dist (make ui). Without a
// build the server still runs and says how to get one.
//
//go:embed all:ui
var uiFiles embed.FS

var uiFS = func() fs.FS { sub, _ := fs.Sub(uiFiles, "ui/dist"); return sub }()

var runIDPattern = regexp.MustCompile(`^[0-9a-f-]{1,64}$`)

var attachmentPattern = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif|webp)$`)

// Limits for pictures sent with a prompt. The agent's API takes up to 5 MB
// per picture; the web interface scales larger ones down before sending.
const (
	maxImages     = 10
	maxImageBytes = 5 << 20
)

type Server struct {
	Manager  *host.Manager
	Store    host.Store
	Defaults host.TurnOptions // image, runtime, credentials, limits for new turns
	GC       host.GCOptions
	// Ctx bounds every turn the server starts. Turns outlive the HTTP
	// request that started them.
	Ctx context.Context
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", serveUI)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "no such endpoint") })
	mux.HandleFunc("GET /api/agent", s.getAgent)
	mux.HandleFunc("GET /api/runs", s.listRuns)
	mux.HandleFunc("GET /api/runs/{id}", s.getRun)
	mux.HandleFunc("POST /api/runs/{id}/cancel", s.cancelTurn)
	mux.HandleFunc("POST /api/runs/{id}/requests/{req}", s.answerRequest)
	mux.HandleFunc("PUT /api/runs/{id}/config", s.putConfig)
	mux.HandleFunc("GET /api/runs/{id}/files", s.listFiles)
	mux.HandleFunc("GET /api/runs/{id}/files/{path...}", s.readFile)
	mux.HandleFunc("GET /api/runs/{id}/diff", s.diff)
	mux.HandleFunc("GET /api/runs/{id}/attachments/{name}", s.getAttachment)
	mux.HandleFunc("POST /api/runs", s.startTurn)
	mux.HandleFunc("POST /api/runs/{id}/turns", s.startTurn)
	mux.HandleFunc("PATCH /api/runs/{id}", s.updateRun)
	mux.HandleFunc("DELETE /api/runs/{id}", s.deleteRun)
	mux.HandleFunc("POST /api/runs/{id}/sandbox", s.wakeSandbox)
	mux.HandleFunc("DELETE /api/runs/{id}/sandbox", s.stopSandbox)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("GET /api/runs/{id}/events", s.streamEvents)
	mux.HandleFunc("POST /api/gc", s.runGC)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.Store.List()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []*host.Run{}
	}
	writeJSON(w, http.StatusOK, runs)
}

// startTurn starts a new run (POST /api/runs) or the next turn of an
// existing one (POST /api/runs/{id}/turns). It answers as soon as the turn
// has begun; progress comes through the event stream.
func (s *Server) startTurn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prompt      string            `json:"prompt"`
		Images      []imageUpload     `json:"images"`
		Owner       string            `json:"owner"`
		IdleTimeout *string           `json:"idleTimeout"`
		Keep        *string           `json:"keep"`
		Config      map[string]string `json:"config"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, (maxImages*maxImageBytes*4/3)+(1<<20))).Decode(&body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, http.StatusRequestEntityTooLarge, "the message is too large")
		return
	}
	if err != nil || (body.Prompt == "" && len(body.Images) == 0) {
		fail(w, http.StatusBadRequest, "body must be JSON with a prompt or pictures")
		return
	}
	o := s.Defaults
	o.Prompt = body.Prompt
	o.Config = body.Config
	if o.Images, err = decodeImages(body.Images); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if id := r.PathValue("id"); id != "" {
		if !runIDPattern.MatchString(id) {
			fail(w, http.StatusBadRequest, "invalid run id")
			return
		}
		o.RunID = id
	} else if body.Owner == "" {
		fail(w, http.StatusBadRequest, "a new run needs an owner: the person who triggers it")
		return
	}
	if body.Owner != "" {
		o.Owner = body.Owner
	}

	if _, o.IdleTimeout, err = optionalDuration(body.IdleTimeout); err != nil {
		fail(w, http.StatusBadRequest, "idleTimeout: "+err.Error())
		return
	}
	if _, o.Keep, err = optionalDuration(body.Keep); err != nil {
		fail(w, http.StatusBadRequest, "keep: "+err.Error())
		return
	}
	// The turn outlives this request; its outcome is in the event stream.
	run, _, perr := s.Manager.Prompt(s.Ctx, o)
	if err = perr; err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

type imageUpload struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64, or a data: URL
}

// decodeImages checks pictures sent with a prompt. Their type is taken from
// their content, not from what the client says.
func decodeImages(in []imageUpload) ([]host.Upload, error) {
	if len(in) > maxImages {
		return nil, fmt.Errorf("at most %d pictures per message", maxImages)
	}
	var out []host.Upload
	for i, img := range in {
		data := img.Data
		if strings.HasPrefix(data, "data:") {
			if j := strings.Index(data, ","); j >= 0 {
				data = data[j+1:]
			}
		}
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("picture %d is not valid base64", i+1)
		}
		if len(b) > maxImageBytes {
			return nil, fmt.Errorf("picture %d is larger than %d MB", i+1, maxImageBytes>>20)
		}
		typ := http.DetectContentType(b)
		if _, ok := host.ImageTypes[typ]; !ok {
			return nil, fmt.Errorf("picture %d is %s; PNG, JPEG, GIF and WebP are supported", i+1, typ)
		}
		name := ""
		if img.Name != "" {
			name = path.Base(img.Name)
		}
		out = append(out, host.Upload{MimeType: typ, Name: name, Data: b})
	}
	return out, nil
}

// getAttachment serves a picture that was sent to the run.
func (s *Server) getAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !attachmentPattern.MatchString(name) {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	}
	f, err := os.Open(s.Store.AttachmentPath(id, name))
	if err != nil {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	}
	defer f.Close()
	for typ, ext := range host.ImageTypes {
		if strings.HasSuffix(name, "."+ext) {
			w.Header().Set("Content-Type", typ)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// stopSandbox ends a run's warm sandbox now instead of waiting for the idle
// timeout. The run keeps its work state.
func (s *Server) stopSandbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return
	}
	s.Manager.Stop(id, "stopped by request")
	w.WriteHeader(http.StatusNoContent)
}

// streamEvents sends a run's event log as server-sent events and then
// follows it. A client resumes with ?after=<seq> or the Last-Event-ID header
// and receives exactly the events it has not seen.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if _, err := s.Store.Load(id); err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	after := int64(-1)
	for _, v := range []string{r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after")} {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			after = n
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// The log file is the single source of truth, so the stream follows the
	// file. Polling is good enough for one machine; a broadcaster replaces it
	// once the server and hosts are separate processes.
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var br *bufio.Reader
	var partial []byte
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if f == nil {
			if opened, err := os.Open(s.Store.EventsPath(id)); err == nil {
				f, br = opened, bufio.NewReaderSize(opened, 1<<20)
			}
		}
		sent := false
		for f != nil {
			chunk, err := br.ReadBytes('\n')
			partial = append(partial, chunk...)
			if err != nil {
				break // incomplete line stays in partial until the rest is written
			}
			line := partial[:len(partial)-1]
			var head struct {
				Seq int64 `json:"seq"`
			}
			if json.Unmarshal(line, &head) == nil && head.Seq > after {
				_, _ = w.Write([]byte("id: " + strconv.FormatInt(head.Seq, 10) + "\ndata: "))
				_, _ = w.Write(line)
				_, _ = w.Write([]byte("\n\n"))
				after, sent = head.Seq, true
			}
			partial = partial[:0]
		}
		if sent {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.Ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) runGC(w http.ResponseWriter, r *http.Request) {
	o := s.GC
	o.DryRun = r.URL.Query().Get("dryRun") != ""
	actions, err := host.GC(r.Context(), s.Store, o)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if actions == nil {
		actions = []host.Action{}
	}
	writeJSON(w, http.StatusOK, actions)
}

// RunGCLoop cleans up at start and then at every interval until Ctx ends.
func (s *Server) RunGCLoop(interval time.Duration) {
	for {
		actions, err := host.GC(s.Ctx, s.Store, s.GC)
		if err != nil {
			log.Printf("gc: %v", err)
		}
		for _, a := range actions {
			log.Printf("gc: %s %s %s: %s %s", a.Do, a.Kind, a.Name, a.Reason, a.Error)
		}
		select {
		case <-s.Ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// optionalDuration reads a duration field of a request. It reports whether
// the field was present; "default" is present with a nil value, which means
// "use the host setting".
func optionalDuration(v *string) (present bool, d *host.Duration, err error) {
	if v == nil {
		return false, nil, nil
	}
	if *v == "default" || *v == "" {
		return true, nil, nil
	}
	parsed, err := host.ParseDuration(*v)
	if err != nil {
		return true, nil, err
	}
	return true, &parsed, nil
}

func (s *Server) runID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return "", false
	}
	return id, true
}

// updateRun changes how long this run's sandbox stays awake after a turn
// ("0s" sleeps right away, "never" stays awake, "default" follows the host
// setting) and how long its work state is kept.
func (s *Server) updateRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body struct {
		IdleTimeout *string `json:"idleTimeout"`
		Keep        *string `json:"keep"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	setIdle, idle, err := optionalDuration(body.IdleTimeout)
	if err != nil {
		fail(w, http.StatusBadRequest, "idleTimeout: "+err.Error())
		return
	}
	_, keep, err := optionalDuration(body.Keep)
	if err != nil {
		fail(w, http.StatusBadRequest, "keep: "+err.Error())
		return
	}
	run, err := s.Manager.Update(id, setIdle, idle, keep)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) deleteRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	run, err := s.Manager.Delete(r.Context(), id)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// wakeSandbox starts the run's sandbox without giving it work.
func (s *Server) wakeSandbox(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	o := s.Defaults
	o.RunID = id
	run, err := s.Manager.Wake(s.Ctx, o)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.LoadSettings())
}

// putSettings replaces the host settings. They apply from the next time a
// value is needed: the idle timeout when a turn ends, the limits when a
// sandbox or turn starts, the retention for new runs.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	set := s.Store.LoadSettings()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&set); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.SaveSettings(set); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.LoadCatalog())
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// cancelTurn stops what the agent is doing. The sandbox stays awake.
func (s *Server) cancelTurn(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if err := s.Manager.Cancel(id); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// answerRequest settles a permission request ({"optionId"}) or a question
// ({"action": "accept"|"decline"|"cancel", "content": {...}}). The outcome
// arrives as request.resolved in the event stream.
func (s *Server) answerRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body struct {
		event.Answer
		By string `json:"by"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	err := s.Manager.Answer(id, r.PathValue("req"), body.Answer, body.By)
	switch {
	case errors.Is(err, host.ErrNoRequest):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// putConfig sets agent options of a run, such as {"model": "opus"}. The
// options on offer are in the run's session.config events and in
// GET /api/agent.
func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body map[string]string
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil || len(body) == 0 {
		fail(w, http.StatusBadRequest, "body must be a JSON object of option ids and values")
		return
	}
	run, err := s.Manager.SetConfig(id, body)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) inspect(w http.ResponseWriter, r *http.Request, args ...string) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.Load(id); err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	out, err := s.Manager.Inspect(r.Context(), id, args...)
	if err != nil {
		msg := err.Error()
		if i := strings.LastIndex(msg, "factory: "); i >= 0 {
			msg = msg[i+len("factory: "):] // the sandbox's own message, without the docker wrapping
		}
		fail(w, http.StatusConflict, msg)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// listFiles returns the run's work tree. It works while the run sleeps.
func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) { s.inspect(w, r, "tree") }

func (s *Server) readFile(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	if p == "" || strings.HasPrefix(p, "-") {
		fail(w, http.StatusBadRequest, "invalid path")
		return
	}
	s.inspect(w, r, "file", p)
}

// diff returns everything the run changed since its first sandbox started.
func (s *Server) diff(w http.ResponseWriter, r *http.Request) { s.inspect(w, r, "diff") }

// serveUI serves the built web interface. Paths that are not files get the
// app itself, which routes on the client.
func serveUI(w http.ResponseWriter, r *http.Request) {
	ui := uiFS
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if f, err := fs.Stat(ui, name); err != nil || f.IsDir() {
		name = "index.html"
	}
	b, err := fs.ReadFile(ui, name)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "The web interface is not part of this build. Build it with `make ui`, then rebuild factory.\nThe API is under /api/.\n")
		return
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

package server

import (
	"errors"
	"io"
	"net/http"

	"golang.org/x/net/websocket"

	"factory/internal/host"
	"factory/internal/terminal"
)

// terminalError is what the browser hears when no shell opens: why, and
// for a sandbox that sleeps or starts, a code it acts on.
type terminalError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// openTerminal joins a person's browser to a shell in the run's sandbox
// over a WebSocket. The browser sends frames as binary messages (see
// package terminal) and gets the shell's output the same way; a text
// message says why no shell opened. Only the run's owner and admins open
// one.
func (s *Server) openTerminal(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if status, err := s.ownRun(r, id, "open a terminal in it"); err != nil {
		fail(w, status, err.Error())
		return
	}
	// Browsers send no preflight for WebSockets, and the guard lets reads
	// through without checking where they come from.
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "this request comes from another site")
		return
	}
	by := personName(r)
	ws := websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.MaxPayloadBytes = terminal.MaxFrame + 1
			shell, err := s.Fleet.Terminal(r.Context(), id, by)
			if err != nil {
				e := terminalError{Error: err.Error()}
				switch {
				case errors.Is(err, host.ErrAsleep):
					e.Code = "asleep"
				case errors.Is(err, host.ErrStarting):
					e.Code = "starting"
				}
				_ = websocket.JSON.Send(ws, e)
				return
			}
			defer shell.Close()
			go func() {
				for {
					var msg []byte
					if websocket.Message.Receive(ws, &msg) != nil || terminal.Forward(shell, msg) != nil {
						break
					}
				}
				// The shell hangs up once its input ends.
				if cw, ok := shell.(interface{ CloseWrite() error }); ok {
					_ = cw.CloseWrite()
				} else {
					_ = shell.Close()
				}
			}()
			buf := make([]byte, 32<<10)
			for {
				n, err := shell.Read(buf)
				if n > 0 && websocket.Message.Send(ws, buf[:n]) != nil {
					return
				}
				if err != nil {
					if !errors.Is(err, io.EOF) {
						_ = websocket.JSON.Send(ws, terminalError{Error: err.Error()})
					}
					return
				}
			}
		},
	}
	ws.ServeHTTP(w, r)
}

package host

import (
	"fmt"
	"net"
	"sync"
	"time"

	"factory/internal/event"
)

// What the agent starts for its turn, it does not need afterwards: the app
// it asked for with "factory app start" to test or take screenshots, and
// servers it started itself in the background. A while after its turn
// they stop, so that a sandbox waiting for the next message holds little
// memory, unless someone opened the preview since the turn ended or still
// has it open: then what runs is looked at and stays. An app a person or a
// visitor started is not the agent's and stays; the Compose services stay
// too, as they came with the sandbox.

// tidyAfter is how long after a turn what the agent started stops.
var tidyAfter = 5 * time.Minute

// armTidyLocked starts the countdown after a turn ended.
func (sb *sandbox) armTidyLocked() {
	sb.stopTidyLocked()
	ended := time.Now()
	sb.tidyTimer = time.AfterFunc(tidyAfter, func() {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		if sb.stopping || sb.closed || sb.occupiedLocked() || sb.previews > 0 || sb.visited.After(ended) {
			return
		}
		sb.send(event.Command{Type: "app-tidy",
			Text: fmt.Sprintf("the agent started it for its turn, which ended %d minutes ago, and nobody has opened the preview since", int(tidyAfter.Minutes()))})
	})
}

func (sb *sandbox) stopTidyLocked() {
	if sb.tidyTimer != nil {
		sb.tidyTimer.Stop()
		sb.tidyTimer = nil
	}
}

// previewConn is a connection to a port of the sandbox from the preview;
// while one is open, someone looks at what runs.
type previewConn struct {
	net.Conn
	sb   *sandbox
	once sync.Once
}

func (c *previewConn) Close() error {
	c.once.Do(func() {
		c.sb.mu.Lock()
		c.sb.previews--
		c.sb.visited = time.Now()
		c.sb.mu.Unlock()
	})
	return c.Conn.Close()
}

// watchPreview counts a connection from the preview until it closes.
func (sb *sandbox) watchPreview(c net.Conn) net.Conn {
	sb.mu.Lock()
	sb.previews++
	sb.visited = time.Now()
	sb.mu.Unlock()
	return &previewConn{Conn: c, sb: sb}
}

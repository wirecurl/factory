package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"factory/internal/event"
)

// Upload is a picture sent with a prompt.
type Upload struct {
	MimeType string `json:"mimeType"`
	Name     string `json:"name,omitempty"`
	Data     []byte `json:"data"`
}

// ImageTypes are the picture formats a prompt may carry, with the file
// extension they are kept under.
var ImageTypes = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
}

// SaveUploads keeps the pictures with the run's log and returns how they
// appear in user.message and in the prompt.
func (s Store) SaveUploads(runID string, ups []Upload) ([]event.Attachment, []event.Image, error) {
	if len(ups) == 0 {
		return nil, nil, nil
	}
	dir := filepath.Dir(s.AttachmentPath(runID, "x"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	var atts []event.Attachment
	var imgs []event.Image
	for _, u := range ups {
		ext, ok := ImageTypes[u.MimeType]
		if !ok {
			return nil, nil, fmt.Errorf("pictures must be PNG, JPEG, GIF or WebP, not %s", u.MimeType)
		}
		sum := sha256.Sum256(u.Data)
		name := hex.EncodeToString(sum[:]) + "." + ext
		if err := os.WriteFile(s.AttachmentPath(runID, name), u.Data, 0o600); err != nil {
			return nil, nil, err
		}
		atts = append(atts, event.Attachment{ID: name, MimeType: u.MimeType, Name: u.Name, Size: len(u.Data)})
		imgs = append(imgs, event.Image{MimeType: u.MimeType, Data: base64.StdEncoding.EncodeToString(u.Data)})
	}
	return atts, imgs, nil
}

func newPreviewKey() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func newForwardKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// PreviewURL is the address a port of the run is published at, or "" when
// the host publishes nothing.
func (m *Manager) PreviewURL(key string, port int) string {
	if m.PreviewDomain == "" || key == "" {
		return ""
	}
	scheme := m.PreviewScheme
	if scheme == "" {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%d-%s.%s/", scheme, port, key, m.PreviewDomain)
}

// withURLs adds the published addresses to a preview.ports payload.
func (sb *sandbox) withURLs(data json.RawMessage) json.RawMessage {
	var d struct {
		Ports []event.Port `json:"ports"`
	}
	_ = json.Unmarshal(data, &d)
	for i := range d.Ports {
		d.Ports[i].URL = sb.m.PreviewURL(sb.run.PreviewKey, d.Ports[i].Port)
	}
	if d.Ports == nil {
		d.Ports = []event.Port{}
	}
	b, _ := json.Marshal(d)
	return b
}

// Errors of DialPort that mean the address is fine but nothing answers.
var (
	ErrNoPreview = errors.New("no run is published at this address")
	ErrAsleep    = errors.New("the run's sandbox is asleep")
	// ErrStarting: the sandbox is awake but cannot be reached yet.
	ErrStarting = errors.New("the run's sandbox is starting")
	// ErrWaking: the sandbox sleeps and is being woken for this visit.
	ErrWaking = errors.New("the run's sandbox is waking up")
	// ErrWakeFailed: the last wake for a visit did not work.
	ErrWakeFailed = errors.New("the run's sandbox could not be woken")
	// ErrAppStarting: the sandbox is awake and its app is being set up
	// and started.
	ErrAppStarting = errors.New("the run's app is starting")
	// ErrAppFailed: the app's last start did not work.
	ErrAppFailed = errors.New("the run's app did not start")
	// ErrCanStart, alongside ErrAsleep or a PortError: a visitor may start
	// the app, waking the sandbox when it sleeps, by asking for it. Merely
	// opening the address does not, so that link previews, crawlers and
	// tabs left open do not.
	ErrCanStart = errors.New("the run's app starts when asked for")
	// ErrCrashed: the run's last sandbox ended without being asked to, so
	// a visit does not wake it again; a person does, in Factory.
	ErrCrashed = errors.New("the run's last sandbox crashed")
)

// PortError is the runner's own reason, such as nothing listening on the
// port.
type PortError struct{ Msg string }

func (e *PortError) Error() string { return e.Msg }

// DialPort connects to a port inside the live sandbox of the run with this
// preview key. A connection counts as activity: the sandbox does not fall
// asleep while its preview is in use.
func (m *Manager) DialPort(ctx context.Context, key string, port int) (net.Conn, error) {
	m.mu.Lock()
	var sb *sandbox
	for _, s := range m.live {
		if s.run.PreviewKey == key {
			sb = s
			break
		}
	}
	m.mu.Unlock()
	if sb == nil {
		runs, _ := m.Store.List()
		for _, r := range runs {
			if r.PreviewKey == key {
				return nil, ErrAsleep
			}
		}
		return nil, ErrNoPreview
	}

	c, err := sb.ask(ctx, strconv.Itoa(port))
	if err != nil {
		return nil, err
	}
	sb.touch()
	return sb.watchPreview(c), nil
}

// ask sends the runner's forward listener a request after the key, and
// returns the connection after its "ok".
func (sb *sandbox) ask(ctx context.Context, request string) (net.Conn, error) {
	sb.mu.Lock()
	fwd, stopping, ready := sb.fwdKey, sb.stopping, sb.ready
	sb.mu.Unlock()
	if stopping || fwd == "" {
		return nil, ErrAsleep
	}
	if !ready {
		return nil, ErrStarting
	}
	ip, err := sb.address(ctx)
	if errors.Is(err, ErrNoAddress) {
		return nil, ErrStarting
	}
	if err != nil {
		return nil, err
	}

	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(event.ForwardPort)))
	if err != nil {
		return nil, fmt.Errorf("the sandbox does not accept connections: %w", err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(c, "%s %s\n", fwd, request); err != nil {
		c.Close()
		return nil, err
	}
	reply, err := readReply(c)
	_ = c.SetDeadline(time.Time{})
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("the sandbox did not answer: %w", err)
	}
	if reply != "ok" {
		c.Close()
		return nil, &PortError{Msg: strings.TrimPrefix(reply, "error ")}
	}
	return c, nil
}

// maxLog bounds what a log request reads from the runner.
const maxLog = 1 << 20

// Logs reads from the run's awake sandbox what its servers printed:
// source "list" gives the list of what there is, as JSON, "port:<n>",
// "compose:<service>" or "compose" one log's end.
func (m *Manager) Logs(ctx context.Context, runID, source string) ([]byte, error) {
	if source == "" || len(source) > 128 || strings.ContainsAny(source, " \t\r\n") {
		return nil, errors.New("want a log source")
	}
	sb := m.liveSandbox(runID)
	if sb == nil {
		if _, err := m.Store.Load(runID); err != nil {
			return nil, err
		}
		return nil, ErrAsleep
	}
	c, err := sb.ask(ctx, "logs "+source)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
	return io.ReadAll(io.LimitReader(c, maxLog))
}

// readReply reads the runner's one-line answer without consuming more.
func readReply(c net.Conn) (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 256 {
		if _, err := io.ReadFull(c, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		b = append(b, one[0])
	}
	return "", errors.New("reply too long")
}

// touch restarts the idle countdown of a sandbox without a turn, at most
// every half minute.
func (sb *sandbox) touch() {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.active = time.Now().UTC()
	if sb.busy() || sb.stopping || time.Since(sb.touched) < 30*time.Second {
		return
	}
	sb.touched = time.Now()
	sb.armIdleLocked(true)
}

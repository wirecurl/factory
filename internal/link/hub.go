package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
)

// Kinds of connection a host keeps open. Data carries previews, so a large
// download does not hold up control messages and events. On control and
// data the server asks and the host answers; on egress it is the other way
// round: the host passes on what its sandboxes send to the internet.
const (
	KindControl = "control"
	KindData    = "data"
	KindEgress  = "egress"
)

// Kinds lists the kinds of connection in the order they are shown.
var Kinds = []string{KindControl, KindData, KindEgress}

type hostKey struct{}

// HostID tells which host a request on an egress connection came from.
func HostID(ctx context.Context) string {
	id, _ := ctx.Value(hostKey{}).(string)
	return id
}

// ErrOffline means the host has no connection to the server right now.
var ErrOffline = errors.New("the host is not connected")

// Registry decides which hosts may connect.
type Registry interface {
	// Allow returns an error when the host with this certificate may not
	// connect, for example because it was removed.
	Allow(hostID string, cert *x509.Certificate) error
}

// Hello is the first line a host sends on a new connection.
type Hello struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
}

// Hub accepts host connections on the server.
type Hub struct {
	CA       *CA
	Registry Registry
	// HTTP serves TLS clients that do not speak the link protocol, such as
	// a host that is joining.
	HTTP http.Handler
	// OnEvent reports what happens to connections: connected, closed,
	// refused. It is called without locks held.
	OnEvent func(hostID, kind, what, detail string)
	// Egress serves the requests hosts send on their egress connections;
	// HostID(r.Context()) is the host that sent one. Without it hosts
	// cannot open an egress connection.
	Egress http.Handler

	PingEvery time.Duration // default 5s

	mu      sync.Mutex
	conns   map[string]map[string]*Conn // host id, kind
	tlsCert tls.Certificate
	httpLn  *chanListener
}

// Conn is one live connection of a host.
type Conn struct {
	HostID      string
	Kind        string
	Remote      string
	Since       time.Time
	TLSVersion  string
	Cipher      string
	CertSerial  string
	CertExpires time.Time
	HostVersion string

	cc        *http2.ClientConn // nil on egress connections, where the host asks
	raw       *meteredConn
	active    atomic.Int64 // requests in progress on an egress connection
	rtt       atomic.Int64 // nanoseconds of the last ping
	lastPing  atomic.Int64 // unix nanoseconds
	pingFails atomic.Int64
}

// ConnStatus is what can be seen of a connection at one moment.
type ConnStatus struct {
	Kind          string    `json:"kind"`
	Remote        string    `json:"remote"`
	Since         time.Time `json:"since"`
	TLSVersion    string    `json:"tlsVersion"`
	Cipher        string    `json:"cipher"`
	CertSerial    string    `json:"certSerial"`
	CertExpires   time.Time `json:"certExpires"`
	HostVersion   string    `json:"hostVersion"`
	RTTMillis     float64   `json:"rttMillis"`
	LastPing      time.Time `json:"lastPing"`
	PingFailures  int64     `json:"pingFailures"`
	BytesIn       int64     `json:"bytesIn"`
	BytesOut      int64     `json:"bytesOut"`
	StreamsActive int       `json:"streamsActive"`
	MaxStreams    uint32    `json:"maxStreams"`
}

func (c *Conn) Status() ConnStatus {
	s := ConnStatus{
		Kind: c.Kind, Remote: c.Remote, Since: c.Since, TLSVersion: c.TLSVersion, Cipher: c.Cipher,
		CertSerial: c.CertSerial, CertExpires: c.CertExpires, HostVersion: c.HostVersion,
		RTTMillis:    float64(c.rtt.Load()) / 1e6,
		PingFailures: c.pingFails.Load(),
		BytesIn:      c.raw.in.Load(), BytesOut: c.raw.out.Load(),
	}
	if c.cc != nil {
		st := c.cc.State()
		s.StreamsActive, s.MaxStreams = st.StreamsActive, st.MaxConcurrentStreams
	} else {
		s.StreamsActive, s.MaxStreams = int(c.active.Load()), egressStreams
	}
	if t := c.lastPing.Load(); t > 0 {
		s.LastPing = time.Unix(0, t).UTC()
	}
	return s
}

// close ends the connection.
func (c *Conn) close() {
	if c.cc != nil {
		c.cc.Close()
	}
	c.raw.Close()
}

// egressStreams is how many requests a host may have in progress at once on
// its egress connection.
const egressStreams = 1000

func (h *Hub) event(hostID, kind, what, detail string) {
	if h.OnEvent != nil {
		h.OnEvent(hostID, kind, what, detail)
	}
}

// Serve accepts connections on ln until it is closed.
func (h *Hub) Serve(ln net.Listener) error {
	cert, err := h.CA.ServerCertificate()
	if err != nil {
		return err
	}
	// The authority goes along, so a joining host can check its fingerprint.
	cert.Certificate = append(cert.Certificate, h.CA.Cert.Raw)
	pool := x509.NewCertPool()
	pool.AddCert(h.CA.Cert)
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    pool,
		NextProtos:   []string{Protocol, "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	}
	h.mu.Lock()
	h.httpLn = &chanListener{addr: ln.Addr(), ch: make(chan net.Conn), done: make(chan struct{})}
	httpLn := h.httpLn
	h.mu.Unlock()
	if h.HTTP != nil {
		hs := &http.Server{Handler: h.HTTP, ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = hs.Serve(httpLn) }()
	}
	defer httpLn.Close()
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go h.handshake(tls.Server(c, cfg))
	}
}

func (h *Hub) handshake(tc *tls.Conn) {
	_ = tc.SetDeadline(time.Now().Add(15 * time.Second))
	if err := tc.Handshake(); err != nil {
		tc.Close()
		return
	}
	st := tc.ConnectionState()
	if st.NegotiatedProtocol != Protocol {
		_ = tc.SetDeadline(time.Time{})
		h.mu.Lock()
		ln := h.httpLn
		h.mu.Unlock()
		if h.HTTP == nil || !ln.offer(tc) {
			tc.Close()
		}
		return
	}
	remote := tc.RemoteAddr().String()
	if len(st.PeerCertificates) == 0 {
		h.event("", "", "refused", "connection from "+remote+" without a host certificate")
		tc.Close()
		return
	}
	cert := st.PeerCertificates[0]
	hostID := cert.Subject.CommonName
	if err := h.Registry.Allow(hostID, cert); err != nil {
		fmt.Fprintf(tc, "error %s\n", err)
		h.event(hostID, "", "refused", fmt.Sprintf("from %s: %v", remote, err))
		tc.Close()
		return
	}
	line, err := readLine(tc, 1024)
	var hello Hello
	if err != nil || json.Unmarshal([]byte(line), &hello) != nil || (hello.Kind != KindControl && hello.Kind != KindData && hello.Kind != KindEgress) {
		fmt.Fprintf(tc, "error bad hello\n")
		tc.Close()
		return
	}
	if hello.Kind == KindEgress && h.Egress == nil {
		fmt.Fprintf(tc, "error this server offers no egress\n")
		tc.Close()
		return
	}
	if _, err := io.WriteString(tc, "ok\n"); err != nil {
		tc.Close()
		return
	}
	_ = tc.SetDeadline(time.Time{})

	raw := newMetered(tc)
	c := &Conn{
		HostID: hostID, Kind: hello.Kind, Remote: remote, Since: time.Now().UTC(),
		TLSVersion: tls.VersionName(st.Version), Cipher: tls.CipherSuiteName(st.CipherSuite),
		CertSerial: cert.SerialNumber.Text(16), CertExpires: cert.NotAfter.UTC(), HostVersion: hello.Version,
		raw: raw,
	}
	if hello.Kind != KindEgress {
		tr := &http2.Transport{ReadIdleTimeout: 15 * time.Second, PingTimeout: 10 * time.Second, WriteByteTimeout: 30 * time.Second}
		cc, err := tr.NewClientConn(raw)
		if err != nil {
			raw.Close()
			return
		}
		c.cc = cc
	}
	h.mu.Lock()
	if h.conns == nil {
		h.conns = map[string]map[string]*Conn{}
	}
	if h.conns[hostID] == nil {
		h.conns[hostID] = map[string]*Conn{}
	}
	old := h.conns[hostID][hello.Kind]
	h.conns[hostID][hello.Kind] = c
	h.mu.Unlock()
	if old != nil {
		old.close() // the host reconnected before the old one was noticed as dead
	}
	h.event(hostID, hello.Kind, "connected", fmt.Sprintf("from %s, %s, host version %s", remote, c.TLSVersion, hello.Version))
	if c.cc == nil {
		go h.serveEgress(c)
		return
	}
	go h.watch(c)
}

// serveEgress answers the host's requests until the connection ends. The
// host measures the round trip time on this connection; the server only
// sees whether it is alive.
func (h *Hub) serveEgress(c *Conn) {
	srv := &http2.Server{
		MaxConcurrentStreams: egressStreams,
		ReadIdleTimeout:      15 * time.Second,
		PingTimeout:          10 * time.Second,
		WriteByteTimeout:     30 * time.Second,
	}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), hostKey{}, c.HostID))
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.active.Add(1)
		defer c.active.Add(-1)
		h.Egress.ServeHTTP(w, r)
	})
	srv.ServeConn(c.raw, &http2.ServeConnOpts{Context: ctx, Handler: handler})
	c.raw.Close()
	h.drop(c, c.raw.why())
}

// watch pings the connection and removes it once it is gone.
func (h *Hub) watch(c *Conn) {
	every := h.PingEvery
	if every <= 0 {
		every = 5 * time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	ping := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		start := time.Now()
		if err := c.cc.Ping(ctx); err != nil {
			if c.pingFails.Add(1) >= 2 {
				c.cc.Close()
			}
			return
		}
		c.pingFails.Store(0)
		c.rtt.Store(int64(time.Since(start)))
		c.lastPing.Store(time.Now().UnixNano())
	}
	ping()
	reason := ""
loop:
	for {
		select {
		case <-c.raw.done:
			reason = c.raw.why()
			break loop
		case <-tick.C:
			ping()
		}
	}
	c.close()
	h.drop(c, reason)
}

// drop forgets a connection that ended.
func (h *Hub) drop(c *Conn, reason string) {
	h.mu.Lock()
	if h.conns[c.HostID][c.Kind] == c {
		delete(h.conns[c.HostID], c.Kind)
		if len(h.conns[c.HostID]) == 0 {
			delete(h.conns, c.HostID)
		}
	}
	h.mu.Unlock()
	h.event(c.HostID, c.Kind, "closed", reason)
}

// Status returns the live connections of every host.
func (h *Hub) Status() map[string][]ConnStatus {
	h.mu.Lock()
	var all []*Conn
	for _, byKind := range h.conns {
		for _, c := range byKind {
			all = append(all, c)
		}
	}
	h.mu.Unlock()
	out := map[string][]ConnStatus{}
	for _, c := range all {
		out[c.HostID] = append(out[c.HostID], c.Status())
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool { return list[i].Kind < list[j].Kind })
	}
	return out
}

// Connected reports whether the host has its control connection.
func (h *Hub) Connected(hostID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conns[hostID][KindControl] != nil
}

// Disconnect closes every connection of a host, as when it is removed.
func (h *Hub) Disconnect(hostID string) {
	h.mu.Lock()
	var cs []*Conn
	for _, c := range h.conns[hostID] {
		cs = append(cs, c)
	}
	h.mu.Unlock()
	for _, c := range cs {
		c.close()
	}
}

// Transport makes requests to a host over its connections. Requests under
// /v1/dial/ use the data connection when there is one.
func (h *Hub) Transport(hostID string) http.RoundTripper { return hostTransport{h, hostID} }

type hostTransport struct {
	h      *Hub
	hostID string
}

func (t hostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	kind := KindControl
	if strings.HasPrefix(req.URL.Path, "/v1/dial/") {
		kind = KindData
	}
	t.h.mu.Lock()
	c := t.h.conns[t.hostID][kind]
	if c == nil {
		c = t.h.conns[t.hostID][KindControl]
	}
	t.h.mu.Unlock()
	if c != nil && c.cc == nil {
		c = nil
	}
	if c == nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, ErrOffline
	}
	return c.cc.RoundTrip(req)
}

// meteredConn counts bytes and notices when the connection ends.
type meteredConn struct {
	net.Conn
	in, out atomic.Int64
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	err     error
}

func newMetered(c net.Conn) *meteredConn { return &meteredConn{Conn: c, done: make(chan struct{})} }

func (c *meteredConn) finish(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
	})
}

func (c *meteredConn) why() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.err == nil:
		return "closed"
	case errors.Is(c.err, io.EOF):
		return "closed by the other side"
	case errors.Is(c.err, net.ErrClosed):
		return "closed here"
	}
	return c.err.Error()
}

func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	if err != nil {
		c.finish(err)
	}
	return n, err
}

func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.out.Add(int64(n))
	if err != nil {
		c.finish(err)
	}
	return n, err
}

func (c *meteredConn) Close() error {
	c.finish(net.ErrClosed)
	return c.Conn.Close()
}

// chanListener hands connections that were already accepted to an
// http.Server.
type chanListener struct {
	addr net.Addr
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func (l *chanListener) offer(c net.Conn) bool {
	select {
	case l.ch <- c:
		return true
	case <-l.done:
		return false
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

// readLine reads up to a newline one byte at a time, so nothing after it is
// consumed.
func readLine(r io.Reader, max int) (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < max {
		if _, err := io.ReadFull(r, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		b = append(b, one[0])
	}
	return "", errors.New("line too long")
}

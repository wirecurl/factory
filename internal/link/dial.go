package link

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
)

// Identity is what a host keeps after joining: its key and certificate, the
// authority it trusts, and where the server is.
type Identity struct {
	HostID string `json:"hostId"`
	Name   string `json:"name"`
	Server string `json:"server"` // host:port of the server's link listener

	cert tls.Certificate
	cas  *x509.CertPool
}

func identityFiles(dir string) (meta, key, cert, ca string) {
	return filepath.Join(dir, "link.json"), filepath.Join(dir, "host.key"), filepath.Join(dir, "host.pem"), filepath.Join(dir, "ca.pem")
}

// LoadIdentity reads a host's identity from dir.
func LoadIdentity(dir string) (*Identity, error) {
	metaPath, keyPath, certPath, caPath := identityFiles(dir)
	b, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, err
	}
	var id Identity
	if err := json.Unmarshal(b, &id); err != nil {
		return nil, err
	}
	if id.cert, err = tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		return nil, err
	}
	caPEM, err := os.ReadFile(caPath)
	if err != nil {
		return nil, err
	}
	id.cas = x509.NewCertPool()
	if !id.cas.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("link: no authority in " + caPath)
	}
	return &id, nil
}

// SaveIdentity writes what NewIdentity or Join produced.
func SaveIdentity(dir string, id *Identity, keyPEM, certPEM, caPEM []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	metaPath, keyPath, certPath, caPath := identityFiles(dir)
	meta, _ := json.MarshalIndent(id, "", "  ")
	for _, f := range []struct {
		path string
		data []byte
	}{{keyPath, keyPEM}, {certPath, certPEM}, {caPath, caPEM}, {metaPath, meta}} {
		if err := os.WriteFile(f.path, f.data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// JoinRequest is what a host sends to join; JoinResponse is the answer.
type JoinRequest struct {
	Token string `json:"token"`
	Name  string `json:"name"`
	CSR   string `json:"csr"` // base64 DER
}

type JoinResponse struct {
	HostID string `json:"hostId"`
	Cert   string `json:"cert"` // PEM
	CA     string `json:"ca"`   // PEM
}

// Join asks the server at addr for a host certificate with a one-time
// token. The server is trusted only if its authority has the given
// fingerprint, which comes with the join command.
func Join(ctx context.Context, addr, fingerprint, token, name, dir string) (*Identity, error) {
	keyPEM, csrDER, err := NewHostKey()
	if err != nil {
		return nil, err
	}
	fingerprint = strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))
	cfg := &tls.Config{
		InsecureSkipVerify: true, // checked below against the pinned authority
		NextProtos:         []string{"http/1.1"},
		MinVersion:         tls.VersionTLS13,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) < 2 {
				return errors.New("the server did not present its authority")
			}
			ca, err := x509.ParseCertificate(raw[len(raw)-1])
			if err != nil {
				return err
			}
			if Fingerprint(ca) != fingerprint {
				return fmt.Errorf("the server's authority has fingerprint %s, not the expected %s", Fingerprint(ca), fingerprint)
			}
			leaf, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			pool := x509.NewCertPool()
			pool.AddCert(ca)
			_, err = leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: ServerName})
			return err
		},
	}
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg}}
	body, _ := json.Marshal(JoinRequest{Token: token, Name: name, CSR: base64.StdEncoding.EncodeToString(csrDER)})
	req, _ := http.NewRequestWithContext(ctx, "POST", "https://"+addr+"/join", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Error == "" {
			e.Error = res.Status
		}
		return nil, fmt.Errorf("join refused: %s", e.Error)
	}
	var jr JoinResponse
	if err := json.Unmarshal(b, &jr); err != nil {
		return nil, err
	}
	id := &Identity{HostID: jr.HostID, Name: name, Server: addr}
	if err := SaveIdentity(dir, id, keyPEM, []byte(jr.Cert), []byte(jr.CA)); err != nil {
		return nil, err
	}
	return LoadIdentity(dir)
}

// IssueLocal gives a host on the server's own machine its identity directly,
// without a join token.
func IssueLocal(ca *CA, hostID, name, server, dir string) (*Identity, error) {
	if id, err := LoadIdentity(dir); err == nil && id.HostID == hostID {
		if leaf, err := x509.ParseCertificate(id.cert.Certificate[0]); err == nil && leaf.CheckSignatureFrom(ca.Cert) == nil {
			if id.Server != server {
				id.Server = server
				meta, _ := json.MarshalIndent(id, "", "  ")
				metaPath, _, _, _ := identityFiles(dir)
				_ = os.WriteFile(metaPath, meta, 0o600)
			}
			return id, nil
		}
	}
	keyPEM, csrDER, err := NewHostKey()
	if err != nil {
		return nil, err
	}
	_, certPEM, err := ca.SignHost(csrDER, hostID)
	if err != nil {
		return nil, err
	}
	if err := SaveIdentity(dir, &Identity{HostID: hostID, Name: name, Server: server}, keyPEM, certPEM, ca.PEM); err != nil {
		return nil, err
	}
	return LoadIdentity(dir)
}

// Leaf is the host's certificate.
func (id *Identity) Leaf() (*x509.Certificate, error) {
	return x509.ParseCertificate(id.cert.Certificate[0])
}

// CertExpires is when the host's certificate runs out.
func (id *Identity) CertExpires() time.Time {
	if leaf, err := x509.ParseCertificate(id.cert.Certificate[0]); err == nil {
		return leaf.NotAfter
	}
	return time.Time{}
}

// RefusedError means the server turned the host away.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return "refused by the server: " + e.Reason }

// DialState is what a host knows about one of its connections.
type DialState struct {
	Kind        string    `json:"kind"`
	State       string    `json:"state"` // connecting, connected, waiting
	Since       time.Time `json:"since"`
	Attempts    int       `json:"attempts"`
	LastError   string    `json:"lastError,omitempty"`
	NextAttempt time.Time `json:"nextAttempt,omitzero"`
	// RTTMillis is the last round trip time the host measured, on the
	// egress connection, where the host is the one asking.
	RTTMillis float64 `json:"rttMillis,omitempty"`
}

// Dialer keeps a host's connections to the server open and serves Handler
// on them.
type Dialer struct {
	ID      *Identity
	Version string
	Handler http.Handler
	// Logf, when set, reports connection changes.
	Logf func(format string, args ...any)

	mu     sync.Mutex
	state  map[string]*DialState
	egress *http2.ClientConn
}

func (d *Dialer) logf(format string, args ...any) {
	if d.Logf != nil {
		d.Logf(format, args...)
	}
}

func (d *Dialer) set(kind string, change func(*DialState)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == nil {
		d.state = map[string]*DialState{}
	}
	s := d.state[kind]
	if s == nil {
		s = &DialState{Kind: kind}
		d.state[kind] = s
	}
	change(s)
}

// State returns the current state of each connection.
func (d *Dialer) State() []DialState {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []DialState
	for _, k := range Kinds {
		if s := d.state[k]; s != nil {
			out = append(out, *s)
		}
	}
	return out
}

// Run keeps the connections open until ctx ends.
func (d *Dialer) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, kind := range Kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.loop(ctx, kind)
		}()
	}
	wg.Wait()
}

func (d *Dialer) loop(ctx context.Context, kind string) {
	backoff := time.Second
	for ctx.Err() == nil {
		d.set(kind, func(s *DialState) {
			s.State, s.Since, s.NextAttempt = "connecting", time.Now().UTC(), time.Time{}
			s.Attempts++
		})
		start := time.Now()
		err := d.serve(ctx, kind)
		if ctx.Err() != nil {
			return
		}
		// A connection that held for a while starts the next wait short.
		if time.Since(start) > 30*time.Second {
			backoff = time.Second
		}
		wait := backoff/2 + rand.N(backoff/2+1)
		msg := "connection ended"
		if err != nil {
			msg = err.Error()
		}
		// A host the server turned away (removed, or its certificate
		// replaced) asks again only rarely; it takes a person to change that.
		var refused *RefusedError
		if errors.As(err, &refused) {
			wait = 10 * time.Minute
		}
		d.logf("link %s: %s; next attempt in %s", kind, msg, wait.Round(time.Millisecond))
		d.set(kind, func(s *DialState) {
			s.State, s.Since, s.LastError, s.NextAttempt = "waiting", time.Now().UTC(), msg, time.Now().Add(wait).UTC()
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if backoff *= 2; backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

// serve makes one connection and serves on it until it ends.
func (d *Dialer) serve(ctx context.Context, kind string) error {
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second},
		Config: &tls.Config{
			Certificates: []tls.Certificate{d.ID.cert},
			RootCAs:      d.ID.cas,
			ServerName:   ServerName,
			NextProtos:   []string{Protocol},
			MinVersion:   tls.VersionTLS13,
		},
	}
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	c, err := dialer.DialContext(dctx, "tcp", d.ID.Server)
	cancel()
	if err != nil {
		return err
	}
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	hello, _ := json.Marshal(Hello{Kind: kind, Version: d.Version})
	if _, err := c.Write(append(hello, '\n')); err != nil {
		c.Close()
		return err
	}
	reply, err := readLine(c, 1024)
	if err != nil {
		c.Close()
		return fmt.Errorf("no answer from the server: %w", err)
	}
	if reply != "ok" {
		c.Close()
		return &RefusedError{Reason: strings.TrimPrefix(reply, "error ")}
	}
	_ = c.SetDeadline(time.Time{})
	d.logf("link %s: connected to %s", kind, d.ID.Server)
	d.set(kind, func(s *DialState) { s.State, s.Since, s.LastError = "connected", time.Now().UTC(), "" })

	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if kind == KindEgress {
		return d.ask(ctx, newMetered(c))
	}
	srv := &http2.Server{
		MaxConcurrentStreams: 1000,
		ReadIdleTimeout:      15 * time.Second,
		PingTimeout:          10 * time.Second,
		WriteByteTimeout:     30 * time.Second,
	}
	raw := newMetered(c)
	srv.ServeConn(raw, &http2.ServeConnOpts{Context: ctx, Handler: d.Handler})
	return errors.New(raw.why())
}

// PEM-encodes a certificate, for callers that store or show one.
func CertPEM(c *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
}

// ask keeps the egress connection, on which the host asks the server, until
// it ends, and measures its round trip time.
func (d *Dialer) ask(ctx context.Context, raw *meteredConn) error {
	tr := &http2.Transport{ReadIdleTimeout: 15 * time.Second, PingTimeout: 10 * time.Second, WriteByteTimeout: 30 * time.Second}
	cc, err := tr.NewClientConn(raw)
	if err != nil {
		raw.Close()
		return err
	}
	d.mu.Lock()
	d.egress = cc
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.egress == cc {
			d.egress = nil
		}
		d.mu.Unlock()
		cc.Close()
		raw.Close()
	}()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	fails := 0
	for {
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		start := time.Now()
		err := cc.Ping(pctx)
		cancel()
		if err != nil {
			if fails++; fails >= 2 {
				return fmt.Errorf("no answer to pings: %w", err)
			}
		} else {
			fails = 0
			rtt := float64(time.Since(start)) / 1e6
			d.set(KindEgress, func(s *DialState) { s.RTTMillis = rtt })
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-raw.done:
			return errors.New(raw.why())
		case <-tick.C:
		}
	}
}

// Egress is how the host asks the server: requests go out on the egress
// connection, and fail with ErrOffline while there is none.
func (d *Dialer) Egress() http.RoundTripper { return egressTransport{d} }

type egressTransport struct{ d *Dialer }

func (t egressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.d.mu.Lock()
	cc := t.d.egress
	t.d.mu.Unlock()
	if cc == nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, ErrOffline
	}
	return cc.RoundTrip(req)
}

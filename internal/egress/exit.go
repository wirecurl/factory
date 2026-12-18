package egress

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"factory/internal/event"
	"factory/internal/link"
	"factory/internal/meter"
	"factory/internal/vault"
)

var runIDPattern = regexp.MustCompile(`^[0-9a-f-]{1,64}$`)

// HeaderRun names the run a request on the egress connection is for.
const HeaderRun = "Factory-Run"

// Paths on the egress connection.
const (
	PathConnect = "/egress/connect" // ?addr=host:port, then a stream both ways
	PathAPI     = "/egress/api/"    // /egress/api/<provider>/<path of the provider's API>
)

// Upstreams are the APIs the model providers serve, by provider.
var Upstreams = map[string]string{
	"anthropic": "https://api.anthropic.com",
}

// RunReach is what people decided about destinations off the policy for
// one run, as allowlist entries: Allow may be reached by the run alone,
// Refused was declined, Asked waits on a decision.
type RunReach struct {
	Allow, Asked, Refused []string
}

// Exit runs on the central server and serves the hosts' egress
// connections.
type Exit struct {
	Vault *vault.Vault
	// Run returns the host a run lives on and the credential it chose.
	Run func(id string) (host, credential string, ok bool)
	// May, when set, tells whether a run may use a credential; the exit
	// then lends it only what it may use. Unset, a run may use any.
	May func(runID string, c vault.Credential) error
	// Policy returns where sandboxes may connect right now.
	Policy func() Policy
	Log    *Log
	// Upstreams overrides the providers' API addresses, for tests.
	Upstreams map[string]string
	// Dial connects to destinations; the default reaches public addresses
	// only.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// RootCAs, for tests, are the authorities trusted instead of the
	// system's.
	RootCAs *x509.CertPool
	// Repo returns a run's GitHub repository (owner/name) and its own
	// branch, "" for none.
	Repo func(runID string) (repo, branch string)
	// Git returns the GitHub credential runs push with, "" for the
	// default, and whether a run may push to any branch of its repository.
	Git func() (credential string, anyBranch bool)
	// GitHubURL overrides GitHub's address, for tests.
	GitHubURL string
	// OnGitHubToken, when set, is told when a run's own GitHub token
	// expired or GitHub refused it, with the event's type and data. It
	// must not block.
	OnGitHubToken func(runID, typ string, d event.GitHubToken)
	// RenewWait is how long a Git request waits for a run's expired token
	// to be renewed before it is refused; default a minute.
	RenewWait time.Duration
	// OnPush, when set, is told of every push to a run's own repository
	// that GitHub accepted, with the branches it updated.
	OnPush func(runID string, branches []string)
	// Meter, when set, gets the tokens of every model answer, by run and
	// credential.
	Meter *meter.Ledger
	// Reach, when set, returns what people decided about destinations off
	// the policy for a run.
	Reach func(runID string) RunReach
	// OnRefused, when set, is told of a connection the allowlist refused
	// that the run may still ask people about, with the entry that would
	// permit it and the port. It must not block.
	OnRefused func(runID, pattern string, port int)

	once sync.Once
	tr   *http.Transport
}

func (e *Exit) init() {
	e.once.Do(func() {
		if e.Dial == nil {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: publicOnly}
			e.Dial = d.DialContext
		}
		if e.Log == nil {
			e.Log = &Log{}
		}
		e.tr = &http.Transport{
			DialContext:         e.Dial,
			TLSClientConfig:     &tls.Config{RootCAs: e.RootCAs},
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConnsPerHost: 32,
		}
	})
}

// Recent returns the latest entries of the log, newest first, optionally of
// one run, and the totals since the server started.
func (e *Exit) Recent(n int, run string) ([]Entry, Totals) {
	e.init()
	return e.Log.Recent(n, run)
}

func (e *Exit) upstream(provider string) string {
	if u, ok := e.Upstreams[provider]; ok {
		return u
	}
	return Upstreams[provider]
}

func plain(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, msg+"\n")
}

func (e *Exit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.init()
	hostID := link.HostID(r.Context())
	runID := r.Header.Get(HeaderRun)
	host, cred, ok := "", "", runIDPattern.MatchString(runID)
	if ok {
		host, cred, ok = e.Run(runID)
	}
	if !ok || host != hostID {
		plain(w, http.StatusForbidden, "Factory: this host has no run "+runID)
		return
	}
	switch {
	case r.URL.Path == PathConnect:
		e.connect(w, r, hostID, runID)
	case strings.HasPrefix(r.URL.Path, PathAPI):
		e.api(w, r, hostID, runID, cred)
	case strings.HasPrefix(r.URL.Path, PathGit):
		e.git(w, r, hostID, runID)
	case strings.HasPrefix(r.URL.Path, PathMCP):
		e.mcp(w, r, hostID, runID)
	default:
		plain(w, http.StatusNotFound, "Factory: no such egress path")
	}
}

// connect opens a connection to an allowed destination and passes bytes
// both ways. TLS stays end to end between the sandbox and the destination.
func (e *Exit) connect(w http.ResponseWriter, r *http.Request, hostID, runID string) {
	addr := r.URL.Query().Get("addr")
	ent := e.Log.start(Entry{Host: hostID, Run: runID, Kind: "tunnel", Target: addr})
	h, ps, err := net.SplitHostPort(addr)
	port, perr := strconv.Atoi(ps)
	if err != nil || perr != nil || h == "" {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, 400, "not a host:port" })
		plain(w, http.StatusBadRequest, "Factory: want host:port")
		return
	}
	var reach RunReach
	if e.Reach != nil {
		reach = e.Reach(runID)
	}
	if !e.Policy().Permits(h, port) && !(Policy{Allow: reach.Allow}).Permits(h, port) {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, 403, "not on the allowlist" })
		plain(w, http.StatusForbidden, e.refusal(runID, h, port, reach))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	c, err := e.Dial(ctx, "tcp", addr)
	cancel()
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, ErrPrivate.Error()) {
			msg = h + " resolves to an address that is not public"
		}
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Failed, 502, msg })
		plain(w, http.StatusBadGateway, "Factory: cannot connect: "+msg)
		return
	}
	up, down := link.ServeStream(w, r, c)
	e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Up, x.Down = Allowed, 200, up, down })
}

// refusal tells the agent why host:port is refused and what happens next,
// and asks people about it when the run may still ask.
func (e *Exit) refusal(runID, host string, port int, r RunReach) string {
	if ip, err := netip.ParseAddr(host); err == nil && !Public(ip) {
		return fmt.Sprintf("Factory: %s is not a public address; sandboxes reach only the internet.", host)
	}
	pat := Pattern(host, port)
	switch {
	case pat == "" || e.OnRefused == nil:
		return fmt.Sprintf("Factory: %s is not on the server's allowlist. Allow it in Settings, Network.", host)
	case Policy{Allow: r.Refused}.Permits(host, port):
		return fmt.Sprintf("Factory: %s was declined for this run. Do not try to reach it another way.", pat)
	case !slices.Contains(r.Asked, pat) && len(r.Asked) >= MaxAsked:
		return fmt.Sprintf("Factory: %s is not on the server's allowlist, and the run already waits on decisions about %d destinations. Say which host you need and why, and wait.", pat, len(r.Asked))
	}
	e.OnRefused(runID, pat, port)
	return fmt.Sprintf("Factory: %s is not on the server's allowlist. The run asks people whether it may reach it; try again once they allowed it.", pat)
}

// authorize puts the secret into a request in the form its kind needs.
func authorize(h http.Header, kind vault.Kind, secret string) {
	h.Del("Authorization")
	h.Del("X-Api-Key")
	switch kind {
	case vault.ClaudeSubscription:
		h.Set("Authorization", "Bearer "+secret)
		if b := h.Get("Anthropic-Beta"); !strings.Contains(b, "oauth-") {
			if b != "" {
				b += ","
			}
			h.Set("Anthropic-Beta", b+"oauth-2025-04-20")
		}
	case vault.AnthropicAPIKey:
		h.Set("X-Api-Key", secret)
	}
}

// apiError answers in the shape the provider's own errors have, so the
// agent shows the message.
func apiError(w http.ResponseWriter, status int, kind, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]string{"type": kind, "message": "Factory: " + msg}})
}

// limitHeaders picks the rate limit headers out of an answer.
func limitHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "anthropic-ratelimit-") && len(v) > 0 {
			out[lk] = v[0]
		}
	}
	return out
}

// errorMessage reads the message out of a provider's error body.
func errorMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(b))
}

// api passes a request on to a model provider with the run's credential.
func (e *Exit) api(w http.ResponseWriter, r *http.Request, hostID, runID, credID string) {
	rest := strings.TrimPrefix(r.URL.Path, PathAPI)
	provider, path, _ := strings.Cut(rest, "/")
	ent := e.Log.start(Entry{Host: hostID, Run: runID, Kind: "api", Target: provider + " /" + path})
	base := e.upstream(provider)
	if base == "" {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, 404, "unknown provider" })
		apiError(w, http.StatusNotFound, "not_found_error", "no provider "+provider)
		return
	}
	cred, secret, err := e.Vault.Lend(provider, credID, func(c vault.Credential) error {
		if e.May == nil {
			return nil
		}
		return e.May(runID, c)
	})
	if err != nil {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, 401, err.Error() })
		apiError(w, http.StatusUnauthorized, "authentication_error", err.Error())
		return
	}
	target, _ := url.Parse(base)
	in := &countingBody{ReadCloser: r.Body}
	r.Body = in
	out := &countingWriter{ResponseWriter: w}
	var status atomic.Int64
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = strings.TrimSuffix(target.Path, "/") + "/" + path
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del(HeaderRun)
			pr.Out.Header.Del("Cookie")
			authorize(pr.Out.Header, cred.Kind, secret)
		},
		Transport:     e.tr,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			status.Store(int64(res.StatusCode))
			limits := limitHeaders(res.Header)
			if res.StatusCode < 400 {
				e.Vault.Used(cred.ID, res.StatusCode, "", limits)
				if e.Meter != nil && path == "v1/messages" {
					res.Body = meter.Body(res.Body, res.Header.Get("Content-Type"), func(a meter.Answer) {
						e.Meter.Record(runID, cred.ID, a)
					})
				}
				return nil
			}
			// Keep the provider's error message, which says nothing secret
			// and tells why the credential did not work.
			res.Body = &errorBody{ReadCloser: res.Body, done: func(b []byte) {
				e.Vault.Used(cred.ID, res.StatusCode, errorMessage(b), limits)
			}}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				status.Store(502)
				apiError(w, http.StatusBadGateway, "api_error", "the provider cannot be reached: "+err.Error())
			}
		},
	}
	rp.ServeHTTP(out, r)
	e.Log.finish(ent, func(x *Entry) {
		x.Status, x.Up, x.Down, x.Credential = int(status.Load()), in.n.Load(), out.n.Load(), cred.Name
		x.Decision = Allowed
		if x.Status == 0 || x.Status >= 500 && x.Status != 529 {
			x.Decision = Failed
		}
	})
}

// Check tests a credential with a request that costs nothing: the list of
// models.
func (e *Exit) Check(ctx context.Context, id string) (bool, string) {
	e.init()
	c, ok := e.Vault.Get(id)
	if !ok {
		return false, "no such credential"
	}
	_, secret, err := e.Vault.For(c.Provider, id)
	if err != nil {
		return false, err.Error()
	}
	ok, msg, limits := e.check(ctx, c, secret)
	e.Vault.Checked(id, ok, msg, limits)
	return ok, msg
}

// check also returns the answer's rate limit headers, so a subscription's
// use shows as soon as the provider sends it.
func (e *Exit) check(ctx context.Context, c vault.Credential, secret string) (bool, string, map[string]string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", e.upstream(c.Provider)+"/v1/models?limit=1", nil)
	if err != nil {
		return false, err.Error(), nil
	}
	req.Header.Set("Anthropic-Version", "2023-06-01")
	authorize(req.Header, c.Kind, secret)
	res, err := e.tr.RoundTrip(req)
	if err != nil {
		return false, "the provider cannot be reached: " + err.Error(), nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<10))
	limits := limitHeaders(res.Header)
	if res.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("%s: %s", res.Status, errorMessage(b)), limits
	}
	return true, "the provider accepts it", limits
}

type countingBody struct {
	io.ReadCloser
	n atomic.Int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	c.n.Add(int64(n))
	return n, err
}

type countingWriter struct {
	http.ResponseWriter
	n atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n.Add(int64(n))
	return n, err
}

func (c *countingWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// errorBody keeps the start of an error answer while it passes through.
type errorBody struct {
	io.ReadCloser
	buf  bytes.Buffer
	done func([]byte)
	once sync.Once
}

func (b *errorBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if room := 4096 - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(n, room)])
	}
	if err != nil {
		b.once.Do(func() { b.done(b.buf.Bytes()) })
	}
	return n, err
}

func (b *errorBody) Close() error {
	b.once.Do(func() { b.done(b.buf.Bytes()) })
	return b.ReadCloser.Close()
}

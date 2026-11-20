package fleet

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"factory/internal/link"
)

// Token lets one host join. Only its hash is stored.
type Token struct {
	Hash    string     `json:"hash"`
	Name    string     `json:"name"`
	Created time.Time  `json:"created"`
	Expires time.Time  `json:"expires"`
	UsedBy  string     `json:"usedBy,omitempty"`
	Used    *time.Time `json:"used,omitempty"`
}

// TokenLifetime is how long a join command can be used.
const TokenLifetime = time.Hour

func (f *Fleet) tokensPath() string { return f.Dir + "/tokens.json" }

func (f *Fleet) loadTokens() {
	b, err := os.ReadFile(f.tokensPath())
	if err != nil {
		return
	}
	var list []*Token
	if json.Unmarshal(b, &list) == nil {
		for _, t := range list {
			f.tokens[t.Hash] = t
		}
	}
}

func (f *Fleet) saveTokensLocked() error {
	list := []*Token{}
	for _, t := range f.tokens {
		// Spent and expired tokens are kept a day, so the interface can say
		// what happened to them.
		if time.Since(t.Expires) < 24*time.Hour {
			list = append(list, t)
		}
	}
	return writeJSON(f.tokensPath(), list)
}

// NewToken makes a one-time join token for a host with this name.
func (f *Fleet) NewToken(name string) (string, Token, error) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	t := &Token{Hash: tokenHash(token), Name: name, Created: time.Now().UTC(), Expires: time.Now().Add(TokenLifetime).UTC()}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[t.Hash] = t
	return token, *t, f.saveTokensLocked()
}

// Tokens lists recent join tokens without their secret.
func (f *Fleet) Tokens() []Token {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Token{}
	for _, t := range f.tokens {
		out = append(out, *t)
	}
	return out
}

// RevokeToken makes an unused token useless.
func (f *Fleet) RevokeToken(hash string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t := f.tokens[hash]; t != nil && t.Used == nil {
		t.Expires = time.Now().UTC()
		_ = f.saveTokensLocked()
	}
}

func newHostID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "h-" + hex.EncodeToString(b)
}

// join spends a token and signs the host's certificate request.
func (f *Fleet) join(req link.JoinRequest) (link.JoinResponse, error) {
	csr, err := base64.StdEncoding.DecodeString(req.CSR)
	if err != nil {
		return link.JoinResponse{}, errors.New("the certificate request is not base64")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.tokens[tokenHash(req.Token)]
	switch {
	case t == nil:
		return link.JoinResponse{}, errors.New("unknown token")
	case t.Used != nil:
		return link.JoinResponse{}, errors.New("this token was used already")
	case time.Now().After(t.Expires):
		return link.JoinResponse{}, errors.New("this token has expired")
	}
	id := newHostID()
	cert, certPEM, err := f.Hub.CA.SignHost(csr, id)
	if err != nil {
		return link.JoinResponse{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = t.Name
	}
	if name == "" {
		name = id
	}
	now := time.Now().UTC()
	t.Used, t.UsedBy = &now, id
	f.hosts[id] = &Host{ID: id, Name: name, Created: now, CertSerial: cert.SerialNumber.Text(16),
		CertFingerprint: link.Fingerprint(cert), CertExpires: cert.NotAfter.UTC()}
	if err := f.saveHostsLocked(); err != nil {
		return link.JoinResponse{}, err
	}
	_ = f.saveTokensLocked()
	f.log = append(f.log, LinkEvent{Time: now, Host: id, What: "joined", Detail: fmt.Sprintf("as %q", name)})
	return link.JoinResponse{HostID: id, Cert: string(certPEM), CA: string(f.Hub.CA.PEM)}, nil
}

// JoinHandler serves joining hosts on the link listener: POST /join, and
// GET /factory with this server's own binary, so a new host needs nothing
// but curl. The join command pins the binary's checksum and the authority's
// fingerprint, so neither needs a public certificate.
func (f *Fleet) JoinHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /join", func(w http.ResponseWriter, r *http.Request) {
		var req link.JoinRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		res, err := f.join(req)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			f.addLog(LinkEvent{Time: time.Now().UTC(), What: "join refused", Detail: fmt.Sprintf("from %s: %v", r.RemoteAddr, err)})
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	mux.HandleFunc("GET /factory", func(w http.ResponseWriter, r *http.Request) {
		self, err := os.Executable()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, self)
	})
	return mux
}

var (
	binOnce sync.Once
	binSum  string
)

// BinarySum is the SHA-256 of the running binary, for join commands.
func BinarySum() string {
	binOnce.Do(func() {
		self, err := os.Executable()
		if err != nil {
			return
		}
		fh, err := os.Open(self)
		if err != nil {
			return
		}
		defer fh.Close()
		h := sha256.New()
		if _, err := io.Copy(h, fh); err == nil {
			binSum = hex.EncodeToString(h.Sum(nil))
		}
	})
	return binSum
}

// JoinCommand is the one command that makes a fresh Linux machine with
// Docker a host of this server.
func (f *Fleet) JoinCommand(server, token, name string) string {
	fp := link.Fingerprint(f.Hub.CA.Cert)
	return fmt.Sprintf("curl -fsSk https://%s/factory -o /tmp/factory && echo '%s  /tmp/factory' | sha256sum -c --quiet && "+
		"sudo install -m 755 /tmp/factory /usr/local/bin/factory && "+
		"sudo factory host install --server %s --fingerprint %s --token %s --name %q",
		server, BinarySum(), server, fp, token, name)
}

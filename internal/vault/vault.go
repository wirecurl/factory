// Package vault keeps the credentials agents use, on the central server
// only. Secrets are encrypted with AES-256-GCM under a key kept in a file of
// its own, apart from the records. Nothing outside this package sees a
// secret except the egress proxy, at the moment it sends a request on.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kind is what sort of secret a credential is.
type Kind string

const (
	// ClaudeSubscription is a token from "claude setup-token": a Claude
	// subscription, valid for a year.
	ClaudeSubscription Kind = "claude-subscription"
	// AnthropicAPIKey is a key from the Anthropic Console, billed per use.
	AnthropicAPIKey Kind = "anthropic-api-key"
	// HetznerDNS and CloudflareDNS are API tokens of DNS providers. The
	// server itself uses them, to prove to the certificate authority that
	// it controls the preview domain; agents never get them.
	HetznerDNS    Kind = "hetzner-dns"
	CloudflareDNS Kind = "cloudflare-dns"
	// GitHubToken is a GitHub personal access token. The server adds it to
	// the Git requests of a run for the run's repository, and opens pull
	// requests with it; agents never get it.
	GitHubToken Kind = "github-token"
)

// What a credential is used for.
const (
	ForAgents = "agents"
	ForDNS    = "dns"
	ForGit    = "git"
)

// KindInfo describes a kind of credential.
type KindInfo struct {
	Kind     Kind   `json:"kind"`
	Provider string `json:"provider"` // whose API it is for
	Use      string `json:"use"`      // ForAgents or ForDNS
	Label    string `json:"label"`
	// Env is the variable the agent in the sandbox reads it from. It gets a
	// placeholder; the egress proxy puts in the real secret.
	Env    string `json:"env"`
	Prefix string `json:"prefix"` // how the secret starts
	// Personal kinds belong to one person, as a subscription does: only
	// runs that person triggers may use one. Other kinds can be shared.
	Personal bool `json:"personal,omitempty"`
	// Lifetime is how long such a secret is valid, when that is known.
	Lifetime time.Duration `json:"-"`
	Help     string        `json:"help"`
	// Steps say how to get such a secret, one step each. Text in backticks
	// is something to type.
	Steps []string `json:"steps,omitempty"`
}

// Kinds are the kinds of credential there are.
var Kinds = []KindInfo{
	{Kind: ClaudeSubscription, Provider: "anthropic", Use: ForAgents, Label: "Claude subscription", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Prefix: "sk-ant-oat", Personal: true, Lifetime: 365 * 24 * time.Hour,
		Help: "Run claude setup-token on any computer with Claude Code and paste the token it prints. It is valid for a year.",
		Steps: []string{
			"On any computer, install Claude Code if it is not there yet; `code.claude.com/docs` says how.",
			"In a terminal, run `claude setup-token`.",
			"A browser opens. Sign in with the Claude account whose Pro or Max plan the agents should use, and allow access.",
			"Back in the terminal, copy the token it prints. It starts with `sk-ant-oat` and is shown only once.",
			"Paste it below. It is valid for a year; runs then count against that plan's 5-hour and weekly limits.",
		}},
	{Kind: AnthropicAPIKey, Provider: "anthropic", Use: ForAgents, Label: "Anthropic API key", Env: "ANTHROPIC_API_KEY",
		Prefix: "sk-ant-api",
		Help:   "Create a key in the Anthropic Console under API keys. Use is billed to its organization.",
		Steps: []string{
			"Sign in to the Anthropic Console at `console.anthropic.com`.",
			"Open Settings, API keys, and choose Create key. Name it after this server so you can tell it apart later.",
			"Copy the key. It starts with `sk-ant-api` and is shown only once.",
			"Paste it below. Use is billed to the key's organization; a spend limit there caps it.",
		}},
	{Kind: HetznerDNS, Provider: "hetzner", Use: ForDNS, Label: "Hetzner API token"},
	{Kind: CloudflareDNS, Provider: "cloudflare", Use: ForDNS, Label: "Cloudflare API token"},
	{Kind: GitHubToken, Provider: "github", Use: ForGit, Label: "GitHub token"},
}

// KindsFor are the kinds of credential used for use.
func KindsFor(use string) []KindInfo {
	var out []KindInfo
	for _, k := range Kinds {
		if k.Use == use {
			out = append(out, k)
		}
	}
	return out
}

// Info returns what is known about a kind.
func Info(k Kind) (KindInfo, bool) {
	for _, i := range Kinds {
		if i.Kind == k {
			return i, true
		}
	}
	return KindInfo{}, false
}

// Placeholder is what the agent gets instead of the secret. It means
// nothing outside Factory.
const Placeholder = "factory-placeholder-not-a-secret"

// Credential is what can be known of a credential without its secret.
type Credential struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     Kind   `json:"kind"`
	Provider string `json:"provider"`
	Owner    string `json:"owner,omitempty"`
	// Hint is the last few characters of the secret, to tell credentials
	// apart.
	Hint    string    `json:"hint"`
	Default bool      `json:"default"` // used by runs that did not choose one
	Created time.Time `json:"created"`
	// ExpiresAt is an estimate from the kind's lifetime.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`

	LastUsed   *time.Time `json:"lastUsed,omitempty"`
	Requests   int64      `json:"requests"`
	LastStatus int        `json:"lastStatus,omitempty"`
	LastError  string     `json:"lastError,omitempty"`
	LastErrAt  *time.Time `json:"lastErrorAt,omitempty"`
	// Limits are the rate limit headers of the provider's last answer, such
	// as the subscription's 5-hour and weekly use.
	Limits   map[string]string `json:"limits,omitempty"`
	LimitsAt *time.Time        `json:"limitsAt,omitempty"`
	Check    *Check            `json:"check,omitempty"`
}

// Check is the result of the last explicit test of a credential.
type Check struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
}

type record struct {
	Credential
	Sealed string `json:"sealed"`
}

// Vault holds the credentials.
type Vault struct {
	path string
	aead cipher.AEAD

	mu    sync.Mutex
	creds map[string]*record
	dirty bool
	timer *time.Timer

	runs    runTokens
	mcpPath string
	mcp     map[string]*mcpRecord
}

// Open loads the credentials in dir, with the key in keyFile. A missing
// key file is created with a new key, but only while there are no
// credentials yet: a lost key must not quietly start over.
func Open(dir, keyFile string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	v := &Vault{path: filepath.Join(dir, "credentials.json"), creds: map[string]*record{}}
	if b, err := os.ReadFile(v.path); err == nil {
		var list []*record
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("%s: %w", v.path, err)
		}
		for _, r := range list {
			v.creds[r.ID] = r
		}
	}
	if err := v.loadRunTokens(dir); err != nil {
		return nil, err
	}
	if err := v.loadRunMCP(dir); err != nil {
		return nil, err
	}
	key, err := os.ReadFile(keyFile)
	switch {
	case errors.Is(err, os.ErrNotExist) && len(v.creds) == 0 && len(v.runs.list) == 0 && len(v.mcp) == 0:
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, fmt.Errorf("the key to the stored credentials is missing (%s): %w", keyFile, err)
	default:
		if key, err = hex.DecodeString(strings.TrimSpace(string(key))); err != nil || len(key) != 32 {
			return nil, fmt.Errorf("%s does not hold a 256-bit key in hex", keyFile)
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if v.aead, err = cipher.NewGCM(block); err != nil {
		return nil, err
	}
	for _, r := range v.creds {
		if _, err := v.open(r); err != nil {
			return nil, fmt.Errorf("credential %s cannot be read with this key: %w", r.Name, err)
		}
	}
	for id, r := range v.runs.list {
		if _, err := v.openSealed(runAAD(id), r.Sealed); err != nil {
			return nil, fmt.Errorf("the GitHub token of run %s cannot be read with this key: %w", id, err)
		}
	}
	for id, r := range v.mcp {
		if _, err := v.openSealed(mcpAAD(id), r.Sealed); err != nil {
			return nil, fmt.Errorf("the MCP servers' headers of run %s cannot be read with this key: %w", id, err)
		}
	}
	return v, nil
}

// seal encrypts secret bound to id: it opens only with the same id.
func (v *Vault) seal(id, secret string) string {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(v.aead.Seal(nonce, nonce, []byte(secret), []byte(id)))
}

func (v *Vault) open(r *record) (string, error) { return v.openSealed(r.ID, r.Sealed) }

func (v *Vault) openSealed(id, sealed string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(b) < v.aead.NonceSize() {
		return "", errors.New("damaged record")
	}
	n := v.aead.NonceSize()
	out, err := v.aead.Open(nil, b[:n], b[n:], []byte(id))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// saveLocked writes the records. The caller holds v.mu.
func (v *Vault) saveLocked() error {
	v.dirty = false
	list := make([]*record, 0, len(v.creds))
	for _, r := range v.creds {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	b, _ := json.MarshalIndent(list, "", "  ")
	tmp := v.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, v.path)
}

// saveSoon writes the records a little later, so that use counts from many
// requests make one write.
func (v *Vault) saveSoonLocked() {
	v.dirty = true
	if v.timer == nil {
		v.timer = time.AfterFunc(5*time.Second, func() {
			v.mu.Lock()
			defer v.mu.Unlock()
			v.timer = nil
			if v.dirty {
				_ = v.saveLocked()
			}
		})
	}
}

// Flush writes pending changes now.
func (v *Vault) Flush() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.dirty {
		return nil
	}
	return v.saveLocked()
}

// List returns every credential, oldest first.
func (v *Vault) List() []Credential {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]Credential, 0, len(v.creds))
	for _, r := range v.creds {
		out = append(out, r.Credential)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Get returns one credential.
func (v *Vault) Get(id string) (Credential, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.creds[id]
	if r == nil {
		return Credential{}, false
	}
	return r.Credential, true
}

// Add stores a new credential. The first one for a provider becomes its
// default.
func (v *Vault) Add(name string, kind Kind, owner, secret string) (Credential, error) {
	info, ok := Info(kind)
	if !ok {
		return Credential{}, fmt.Errorf("unknown kind of credential %q", kind)
	}
	secret = strings.TrimSpace(secret)
	name = strings.TrimSpace(name)
	switch {
	case secret == "":
		return Credential{}, errors.New("the secret is empty")
	case strings.ContainsAny(secret, " \t\r\n"):
		return Credential{}, errors.New("the secret contains spaces or line breaks; paste only the token")
	case !strings.HasPrefix(secret, info.Prefix):
		for _, other := range Kinds {
			if other.Kind != kind && other.Prefix != "" && strings.HasPrefix(secret, other.Prefix) {
				return Credential{}, fmt.Errorf("this looks like %s, not %s", article(other.Label), article(info.Label))
			}
		}
		return Credential{}, fmt.Errorf("%s starts with %s", article(info.Label), info.Prefix)
	}
	if name == "" {
		name = info.Label
	}
	idb := make([]byte, 6)
	_, _ = rand.Read(idb)
	now := time.Now().UTC()
	c := Credential{ID: "c-" + hex.EncodeToString(idb), Name: name, Kind: kind, Provider: info.Provider, Owner: owner,
		Hint: secret[len(secret)-4:], Created: now}
	if info.Lifetime > 0 {
		exp := now.Add(info.Lifetime)
		c.ExpiresAt = &exp
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	c.Default = true
	for _, r := range v.creds {
		if r.Provider == c.Provider && r.Default {
			c.Default = false
		}
	}
	v.creds[c.ID] = &record{Credential: c, Sealed: v.seal(c.ID, secret)}
	return c, v.saveLocked()
}

// article puts "a" or "an" before a label.
func article(label string) string {
	if strings.ContainsRune("AEIOU", rune(label[0])) {
		return "an " + label
	}
	return "a " + label
}

// ErrNotFound means there is no credential with that id.
var ErrNotFound = errors.New("no such credential")

// Remove deletes a credential and its secret. If it was the default, the
// oldest other one for the provider takes its place.
func (v *Vault) Remove(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.creds[id]
	if r == nil {
		return ErrNotFound
	}
	delete(v.creds, id)
	if r.Default {
		var next *record
		for _, o := range v.creds {
			if o.Provider == r.Provider && (next == nil || o.Created.Before(next.Created)) {
				next = o
			}
		}
		if next != nil {
			next.Default = true
		}
	}
	return v.saveLocked()
}

// Update renames a credential or makes it the default for its provider.
func (v *Vault) Update(id string, name *string, makeDefault bool) (Credential, error) {
	return v.update(id, func(r *record) {
		if name != nil {
			if n := strings.TrimSpace(*name); n != "" {
				r.Name = n
			}
		}
		if makeDefault {
			for _, o := range v.creds {
				if o.Provider == r.Provider {
					o.Default = o == r
				}
			}
		}
	})
}

// SetOwner gives a credential to a person, by their id, or to nobody.
func (v *Vault) SetOwner(id, owner string) (Credential, error) {
	return v.update(id, func(r *record) { r.Owner = owner })
}

func (v *Vault) update(id string, change func(*record)) (Credential, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.creds[id]
	if r == nil {
		return Credential{}, ErrNotFound
	}
	change(r)
	return r.Credential, v.saveLocked()
}

// For picks the credential a run uses for a provider: the one it chose if
// that still exists, else the provider's default. It returns the secret
// too, which the caller must not keep or log.
func (v *Vault) For(provider, id string) (Credential, string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.creds[id]
	if r == nil || r.Provider != provider {
		r = nil
		for _, o := range v.creds {
			if o.Provider == provider && o.Default {
				r = o
			}
		}
	}
	if r == nil {
		return Credential{}, "", fmt.Errorf("no credential for %s is connected; add one in Settings, Credentials", provider)
	}
	secret, err := v.open(r)
	if err != nil {
		return Credential{}, "", err
	}
	return r.Credential, secret, nil
}

// Resolve is For without the secret.
func (v *Vault) Resolve(provider, id string) (Credential, error) {
	c, _, err := v.For(provider, id)
	return c, err
}

// ErrNoCredential means no credential for the provider is connected.
var ErrNoCredential = errors.New("no credential is connected; add one in Settings, Credentials")

// Lend picks the credential a run's agent uses for a provider. may says
// whether the run may use one. The one with id is taken if it is still
// there, or refused with may's reason; it is never swapped for another.
// Without it, the first the run may use of: the default, a subscription
// (which may allows only of the run's own person), a shared one, oldest
// first. The secret comes along; the caller must not keep or log it.
func (v *Vault) Lend(provider, id string, may func(Credential) error) (Credential, string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if r := v.creds[id]; r != nil && r.Provider == provider {
		if err := may(r.Credential); err != nil {
			return Credential{}, "", err
		}
		return v.lentLocked(r)
	}
	rank := func(r *record) int {
		switch info, _ := Info(r.Kind); {
		case r.Default:
			return 0
		case info.Personal:
			return 1
		}
		return 2
	}
	var pick *record
	var refused error
	for _, r := range v.creds {
		if r.Provider != provider {
			continue
		}
		if err := may(r.Credential); err != nil {
			if refused == nil || r.Default {
				refused = err
			}
			continue
		}
		if pick == nil || rank(r) < rank(pick) || rank(r) == rank(pick) && r.Created.Before(pick.Created) {
			pick = r
		}
	}
	switch {
	case pick != nil:
		return v.lentLocked(pick)
	case refused != nil:
		return Credential{}, "", fmt.Errorf("%w. No other credential may be used for this run: add your own subscription or a shared API key in Settings, Credentials", refused)
	}
	return Credential{}, "", fmt.Errorf("%s: %w", provider, ErrNoCredential)
}

func (v *Vault) lentLocked(r *record) (Credential, string, error) {
	secret, err := v.open(r)
	if err != nil {
		return Credential{}, "", err
	}
	return r.Credential, secret, nil
}

// Used records a request made with a credential: its status and, when
// the answer had them, the provider's rate limit headers.
func (v *Vault) Used(id string, status int, errMsg string, limits map[string]string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.creds[id]
	if r == nil {
		return
	}
	now := time.Now().UTC()
	r.LastUsed = &now
	r.Requests++
	r.LastStatus = status
	if errMsg != "" {
		r.LastError, r.LastErrAt = errMsg, &now
	}
	r.noteLimits(limits, now)
	v.saveSoonLocked()
}

// noteLimits keeps the rate limit headers of an answer. They add to what
// is known: a refusal may carry only the window that ran out, and the use
// of the others still stands.
func (r *record) noteLimits(limits map[string]string, now time.Time) {
	if len(limits) == 0 {
		return
	}
	merged := make(map[string]string, len(r.Limits)+len(limits))
	for k, v := range r.Limits {
		merged[k] = v
	}
	for k, v := range limits {
		merged[k] = v
	}
	r.Limits, r.LimitsAt = merged, &now
}

// Checked records the result of testing a credential and the rate limit
// headers of the provider's answer, if it had any.
func (v *Vault) Checked(id string, ok bool, msg string, limits map[string]string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if r := v.creds[id]; r != nil {
		now := time.Now().UTC()
		r.Check = &Check{At: now, OK: ok, Message: msg}
		r.noteLimits(limits, now)
		if ok {
			r.LastError, r.LastErrAt = "", nil
		}
		_ = v.saveLocked()
	}
}

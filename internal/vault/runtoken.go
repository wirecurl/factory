package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Run tokens are GitHub tokens a run's caller hands over for that run
// alone, such as a GitHub App's installation token that lasts an hour.
// They are kept apart from the credentials, in run-tokens.json, sealed with
// the same key and bound to their run: a record copied to another run does
// not open.

// RunToken is what is known of a run's own GitHub token, without it.
type RunToken struct {
	// Kind is what the token's prefix says it is: installation, personal,
	// oauth or user.
	Kind string `json:"kind"`
	// ExpiresAt is when it stops working, as its caller said; nil when
	// that is not known.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Set is when it was handed over.
	Set time.Time `json:"set"`
}

// Expired reports whether the token has expired at now.
func (t RunToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

type runRecord struct {
	RunToken
	Sealed string `json:"sealed"`
}

// runTokens is the vault's part for run tokens. Vault.mu guards it.
type runTokens struct {
	path string
	list map[string]*runRecord
	// renewed holds a channel per run someone waits on; it is closed when
	// the run's token changes.
	renewed map[string]chan struct{}
	// noted is what was told about each run's current token, so that each
	// kind of trouble is told once per token.
	noted map[string]map[string]bool
}

func runAAD(runID string) string { return "run:" + runID }

func (v *Vault) loadRunTokens(dir string) error {
	v.runs = runTokens{path: filepath.Join(dir, "run-tokens.json"), renewed: map[string]chan struct{}{}, noted: map[string]map[string]bool{}}
	b, err := os.ReadFile(v.runs.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if err := json.Unmarshal(b, &v.runs.list); err != nil {
			return fmt.Errorf("%s: %w", v.runs.path, err)
		}
	}
	if v.runs.list == nil {
		v.runs.list = map[string]*runRecord{}
	}
	return nil
}

func (v *Vault) saveRunTokensLocked() error {
	b, _ := json.MarshalIndent(v.runs.list, "", "  ")
	tmp := v.runs.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, v.runs.path)
}

// githubPrefixes say what a GitHub token is by how it starts.
var githubPrefixes = []struct{ prefix, kind string }{
	{"ghs_", "installation"},
	{"github_pat_", "personal"},
	{"ghp_", "personal"},
	{"gho_", "oauth"},
	{"ghu_", "user"},
}

// GitHubTokenKind says what kind of GitHub token secret is, by its prefix:
// installation, personal, oauth or user; "" when it does not look like one.
func GitHubTokenKind(secret string) string {
	for _, p := range githubPrefixes {
		if strings.HasPrefix(secret, p.prefix) {
			return p.kind
		}
	}
	return ""
}

// CheckRunToken checks what a caller hands over as a run's token, before
// anyone is asked about it, and returns its kind.
func CheckRunToken(secret string, expiresAt *time.Time) (string, error) {
	secret = strings.TrimSpace(secret)
	kind := GitHubTokenKind(secret)
	switch {
	case secret == "":
		return "", errors.New("the token is empty")
	case strings.ContainsAny(secret, " \t\r\n"):
		return "", errors.New("the token contains spaces or line breaks; send only the token")
	case kind == "":
		return "", errors.New("a GitHub token starts with ghs_, github_pat_, ghp_, gho_ or ghu_")
	case expiresAt != nil && !time.Now().Before(*expiresAt):
		return "", errors.New("the token has expired already")
	}
	return kind, nil
}

// SetRunToken gives a run a GitHub token of its own, or replaces the one it
// has. Its Git requests and GitHub calls use it from the next one on, and
// whoever waits for a renewal goes on.
func (v *Vault) SetRunToken(runID, secret string, expiresAt *time.Time) (RunToken, error) {
	if runID == "" {
		return RunToken{}, errors.New("a run token needs a run")
	}
	secret = strings.TrimSpace(secret)
	kind, err := CheckRunToken(secret, expiresAt)
	if err != nil {
		return RunToken{}, err
	}
	t := RunToken{Kind: kind, Set: time.Now().UTC()}
	if expiresAt != nil {
		e := expiresAt.UTC()
		t.ExpiresAt = &e
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	old, had := v.runs.list[runID]
	v.runs.list[runID] = &runRecord{RunToken: t, Sealed: v.seal(runAAD(runID), secret)}
	if err := v.saveRunTokensLocked(); err != nil {
		if had {
			v.runs.list[runID] = old
		} else {
			delete(v.runs.list, runID)
		}
		return RunToken{}, err
	}
	v.changedRunLocked(runID)
	return t, nil
}

// changedRunLocked wakes those waiting for the run's token and forgets
// what was told about the one before.
func (v *Vault) changedRunLocked(runID string) {
	delete(v.runs.noted, runID)
	if ch, ok := v.runs.renewed[runID]; ok {
		close(ch)
		delete(v.runs.renewed, runID)
	}
}

// RunToken returns what is known of the run's own token.
func (v *Vault) RunToken(runID string) (RunToken, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r := v.runs.list[runID]
	if r == nil {
		return RunToken{}, false
	}
	return r.RunToken, true
}

// RemoveRunToken forgets the run's own token, if it has one.
func (v *Vault) RemoveRunToken(runID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	old, ok := v.runs.list[runID]
	if !ok {
		return nil
	}
	delete(v.runs.list, runID)
	if err := v.saveRunTokensLocked(); err != nil {
		v.runs.list[runID] = old
		return err
	}
	v.changedRunLocked(runID)
	return nil
}

// RunTokens returns the runs that have a token of their own, and when it
// was set.
func (v *Vault) RunTokens() map[string]time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make(map[string]time.Time, len(v.runs.list))
	for id, r := range v.runs.list {
		out[id] = r.Set
	}
	return out
}

// Renewed returns a channel that is closed when the run's token changes.
func (v *Vault) Renewed(runID string) <-chan struct{} {
	v.mu.Lock()
	defer v.mu.Unlock()
	ch, ok := v.runs.renewed[runID]
	if !ok {
		ch = make(chan struct{})
		v.runs.renewed[runID] = ch
	}
	return ch
}

// FirstNote reports whether what is to be told about the run's current
// token is new: true once per token and what, false after, and false for
// a run without a token of its own.
func (v *Vault) FirstNote(runID, what string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.runs.list[runID] == nil {
		return false
	}
	seen := v.runs.noted[runID]
	if seen == nil {
		seen = map[string]bool{}
		v.runs.noted[runID] = seen
	}
	if seen[what] {
		return false
	}
	seen[what] = true
	return true
}

// RunTokenName names a run's own token in logs and messages.
const RunTokenName = "the run's own GitHub token"

// GitHubAccess is the token a run reaches GitHub with. The caller must not
// keep or log Secret.
type GitHubAccess struct {
	Secret string
	// Name says which token it is: the credential's name, or RunTokenName.
	Name string
	// Own reports that it is the run's own token.
	Own  bool
	Kind string
}

// TokenExpiredError means a run's own GitHub token expired and no new one
// has arrived.
type TokenExpiredError struct{ At time.Time }

func (e *TokenExpiredError) Error() string {
	return "the run's GitHub token expired at " + e.At.Format(time.RFC3339) + " and no new one has arrived"
}

// ErrNoGitHub means neither the run nor the server has a GitHub token.
var ErrNoGitHub = errors.New("no GitHub token is connected; add one in Settings, Git")

// GitHub picks the token a run reaches GitHub with: its own when its caller
// gave one, else the server's credential credID or the default; runID ""
// asks for the server's. A run with a token of its own never falls back to
// the server's, not even when its own has expired: the server's may reach
// what the caller did not mean to give the run.
func (v *Vault) GitHub(runID, credID string) (GitHubAccess, error) {
	v.mu.Lock()
	if r := v.runs.list[runID]; r != nil {
		t, sealed := r.RunToken, r.Sealed
		v.mu.Unlock()
		a := GitHubAccess{Name: RunTokenName, Own: true, Kind: t.Kind}
		if t.Expired(time.Now()) {
			return a, &TokenExpiredError{At: *t.ExpiresAt}
		}
		secret, err := v.openSealed(runAAD(runID), sealed)
		if err != nil {
			return a, err
		}
		a.Secret = secret
		return a, nil
	}
	v.mu.Unlock()
	c, secret, err := v.For("github", credID)
	if err != nil {
		return GitHubAccess{}, ErrNoGitHub
	}
	return GitHubAccess{Secret: secret, Name: c.Name, Kind: GitHubTokenKind(secret)}, nil
}

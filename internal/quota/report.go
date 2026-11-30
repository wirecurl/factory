package quota

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"factory/internal/vault"
)

// A person can let their own Claude Code sessions report a subscription's
// windows to Factory: a status line script sends what Claude Code shows in
// its status line, with a report token. The token belongs to one person and
// is bound to one credential.

// ReportToken lets the computer it was given to report one credential's
// windows. The token itself is kept only as its hash.
type ReportToken struct {
	ID         string `json:"id"`
	Hash       string `json:"hash"`
	Credential string `json:"credential"`
	// User is the id of the person who made it.
	User     string     `json:"user"`
	Name     string     `json:"name"`
	Hint     string     `json:"hint"` // its last four characters
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"lastUsed,omitempty"`
}

// ReportEvery is how often one token may report.
const ReportEvery = time.Minute

// Report errors.
var (
	ErrBadToken        = errors.New("this report token is not valid, or no longer")
	ErrOtherCredential = errors.New("this report token is for another credential")
	ErrTooSoon         = errors.New("one report a minute per token")
	ErrNoToken         = errors.New("no such report token")
)

// reportTokenPrefix starts every report token, to tell it from an API key.
const reportTokenPrefix = "fxr_"

func (s *Store) tokensPath() string { return filepath.Join(s.dir, "report-tokens.json") }

// loadTokensLocked reads the tokens the first time they are needed.
func (s *Store) loadTokensLocked() {
	if s.tokens != nil {
		return
	}
	s.tokens = []*ReportToken{}
	if b, err := os.ReadFile(s.tokensPath()); err == nil {
		_ = json.Unmarshal(b, &s.tokens)
	}
}

func (s *Store) saveTokensLocked() error {
	b, _ := json.MarshalIndent(s.tokens, "", "  ")
	tmp := s.tokensPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.tokensPath())
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// NewToken makes a report token for a credential, by a person. It returns
// the token's secret, which is shown this once.
func (s *Store) NewToken(cred, user, name string) (ReportToken, string, error) {
	if err := checkCred(cred); err != nil {
		return ReportToken{}, "", err
	}
	name, err := cleanLabel(name, "name")
	if err != nil {
		return ReportToken{}, "", err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	secret := reportTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	t := &ReportToken{ID: "r-" + hex.EncodeToString(id), Hash: hashToken(secret), Credential: cred, User: user, Name: name,
		Hint: secret[len(secret)-4:], Created: s.now()}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	s.tokens = append(s.tokens, t)
	return *t, secret, s.saveTokensLocked()
}

// Tokens lists the report tokens of a credential, oldest first.
func (s *Store) Tokens(cred string) []ReportToken {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	out := []ReportToken{}
	for _, t := range s.tokens {
		if t.Credential == cred {
			out = append(out, *t)
		}
	}
	return out
}

// Token returns a credential's report token by its id.
func (s *Store) Token(cred, id string) (ReportToken, bool) {
	for _, t := range s.Tokens(cred) {
		if t.ID == id {
			return t, true
		}
	}
	return ReportToken{}, false
}

// RevokeToken removes a report token of a credential.
func (s *Store) RevokeToken(cred, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	n := len(s.tokens)
	s.tokens = slices.DeleteFunc(s.tokens, func(t *ReportToken) bool { return t.Credential == cred && t.ID == id })
	if len(s.tokens) == n {
		return ErrNoToken
	}
	delete(s.reported, id)
	return s.saveTokensLocked()
}

// forgetTokensLocked removes every report token of a credential.
func (s *Store) forgetTokensLocked(cred string) error {
	s.loadTokensLocked()
	n := len(s.tokens)
	s.tokens = slices.DeleteFunc(s.tokens, func(t *ReportToken) bool { return t.Credential == cred })
	if len(s.tokens) == n {
		return nil
	}
	return s.saveTokensLocked()
}

// ByToken returns the report token a secret belongs to.
func (s *Store) ByToken(secret string) (ReportToken, bool) {
	if !strings.HasPrefix(secret, reportTokenPrefix) {
		return ReportToken{}, false
	}
	h := hashToken(secret)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadTokensLocked()
	for _, t := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(h)) == 1 {
			return *t, true
		}
	}
	return ReportToken{}, false
}

// Report is what a person's Claude Code session reports: the windows as
// its status line gets them (rate_limits.five_hour and .seven_day of the
// status line's JSON), when it saw them, and which computer it runs on.
type Report struct {
	FiveHour *ReportWindow `json:"five_hour"`
	SevenDay *ReportWindow `json:"seven_day"`
	// ObservedAt is when the session saw the figures: seconds since the
	// epoch, or a time as in RFC 3339.
	ObservedAt json.RawMessage `json:"observed_at"`
	Device     string          `json:"device"`
	// Credential, when given, must be the token's.
	Credential string `json:"credential"`
}

// ReportWindow is one window of a report.
type ReportWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	// ResetsAt is in seconds since the epoch.
	ResetsAt *float64 `json:"resets_at"`
}

// BadReport is a report that cannot be taken.
type BadReport struct{ msg string }

func (e *BadReport) Error() string { return e.msg }

// Accept checks a report sent with a token and keeps it as a sample of the
// token's credential. A report for another credential, a second one within
// a minute, and one that says nothing are refused.
func (s *Store) Accept(t ReportToken, r Report) (Sample, error) {
	if r.Credential != "" && r.Credential != t.Credential {
		return Sample{}, ErrOtherCredential
	}
	now := s.now()
	x := Sample{Source: FromReport}
	var err error
	if x.Five, err = r.FiveHour.window("five_hour"); err != nil {
		return Sample{}, err
	}
	if x.Week, err = r.SevenDay.window("seven_day"); err != nil {
		return Sample{}, err
	}
	if x.Five == nil && x.Week == nil {
		return Sample{}, &BadReport{"the report has neither five_hour nor seven_day with used_percentage"}
	}
	if x.Device, err = cleanLabel(r.Device, "device"); err != nil {
		return Sample{}, err
	}
	// The session's time, unless the clocks are too far apart: then the
	// time it arrived, and the session's kept.
	x.At = now
	if at, ok := observedAt(r.ObservedAt); ok && !at.After(now.Add(time.Minute)) && now.Sub(at) <= 10*time.Minute {
		if at.Before(now) {
			x.At = at
		}
	} else if len(r.ObservedAt) > 0 {
		x.Other = map[string]any{"observed_at": r.ObservedAt}
	}

	s.mu.Lock()
	if last, ok := s.reported[t.ID]; ok && now.Sub(last) < ReportEvery {
		s.mu.Unlock()
		return Sample{}, ErrTooSoon
	}
	if s.reported == nil {
		s.reported = map[string]time.Time{}
	}
	s.reported[t.ID] = now
	s.loadTokensLocked()
	for _, o := range s.tokens {
		if o.ID == t.ID {
			o.LastUsed = &now
			_ = s.saveTokensLocked()
		}
	}
	s.mu.Unlock()
	if _, err := s.Add(t.Credential, x); err != nil {
		return Sample{}, err
	}
	return x, nil
}

// window reads a reported window; nil when the report leaves it out.
func (w *ReportWindow) window(name string) (*vault.Window, error) {
	if w == nil || w.UsedPercentage == nil {
		return nil, nil
	}
	used := *w.UsedPercentage
	if math.IsNaN(used) || used < 0 || used > 1000 {
		return nil, &BadReport{name + ".used_percentage must be a percentage"}
	}
	out := &vault.Window{Used: used, Full: used >= 100}
	if w.ResetsAt != nil {
		if *w.ResetsAt < 0 || math.IsNaN(*w.ResetsAt) || math.IsInf(*w.ResetsAt, 0) {
			return nil, &BadReport{name + ".resets_at must be seconds since the epoch"}
		}
		out.Resets = epochSeconds(*w.ResetsAt)
	}
	return out, nil
}

// observedAt reads the report's time.
func observedAt(raw json.RawMessage) (time.Time, bool) {
	if len(raw) == 0 {
		return time.Time{}, false
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		if t, err := time.Parse(time.RFC3339, str); err == nil {
			return t.UTC(), true
		}
		if f, err := strconv.ParseFloat(str, 64); err == nil && f > 0 {
			return time.Unix(epochSeconds(f), 0).UTC(), true
		}
		return time.Time{}, false
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil && f > 0 && !math.IsInf(f, 0) {
		return time.Unix(epochSeconds(f), 0).UTC(), true
	}
	return time.Time{}, false
}

// cleanLabel checks a short name a person or a script gives.
func cleanLabel(s, what string) (string, error) {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 64 {
		return "", &BadReport{fmt.Sprintf("%s is longer than 64 characters", what)}
	}
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return "", &BadReport{fmt.Sprintf("%s has characters that cannot be shown", what)}
	}
	return s, nil
}

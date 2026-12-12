package vault

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Fake tokens, shaped like GitHub's.
const (
	runTokenA   = "ghs_fakeInstallationTokenForRunA0001"
	runTokenB   = "ghs_fakeInstallationTokenForRunB0002"
	serverToken = "github_pat_fakeServerToken0003"
)

func TestRunTokensAreSealedBoundToTheirRunAndKept(t *testing.T) {
	dir, key := t.TempDir(), filepath.Join(t.TempDir(), "vault.key")
	v, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	got, err := v.SetRunToken("run-a", " "+runTokenA+"\n", &exp)
	if err != nil || got.Kind != "installation" || got.ExpiresAt == nil || got.Set.IsZero() {
		t.Fatalf("set = %+v %v", got, err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "run-tokens.json"))
	if strings.Contains(string(raw), "fakeInstallation") {
		t.Fatal("the run token is stored in the clear")
	}
	// A run's record copied to another run does not open there.
	var list map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	list["run-b"] = list["run-a"]
	moved, _ := json.Marshal(list)
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "run-tokens.json"), moved, 0o600)
	if _, err := Open(other, key); err == nil || !strings.Contains(err.Error(), "run-b") {
		t.Fatalf("a record moved to another run opened: %v", err)
	}
	// With the key, it comes back after a restart; without, nothing starts over.
	again, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := again.GitHub("run-a", ""); err != nil || a.Secret != runTokenA || !a.Own || a.Name != RunTokenName {
		t.Fatalf("after restart = %+v %v", a, err)
	}
	if _, err := Open(dir, filepath.Join(t.TempDir(), "other.key")); err == nil {
		t.Fatal("a missing key started over while run tokens are stored")
	}
	if err := again.RemoveRunToken("run-a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := again.RunToken("run-a"); ok || len(again.RunTokens()) != 0 {
		t.Fatal("the token is still there")
	}
	if err := again.RemoveRunToken("run-a"); err != nil {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestRunTokensAreChecked(t *testing.T) {
	v, err := Open(t.TempDir(), filepath.Join(t.TempDir(), "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Second)
	for _, c := range []struct {
		run, token string
		exp        *time.Time
		want       string
	}{
		{"", runTokenA, nil, "needs a run"},
		{"r", "  ", nil, "empty"},
		{"r", "ghs_a b", nil, "spaces"},
		{"r", "sk-ant-api03-x", nil, "starts with ghs_"},
		{"r", runTokenA, &past, "expired already"},
	} {
		if _, err := v.SetRunToken(c.run, c.token, c.exp); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q %q: %v", c.run, c.token, err)
		}
	}
	if len(v.RunTokens()) != 0 {
		t.Fatal("a refused token was kept")
	}
	for token, kind := range map[string]string{"ghs_x": "installation", "github_pat_x": "personal", "ghp_x": "personal", "gho_x": "oauth", "ghu_x": "user", "x": ""} {
		if got := GitHubTokenKind(token); got != kind {
			t.Errorf("%s: %q", token, got)
		}
	}
}

func TestGitHubPicksTheRunsTokenAndNeverFallsBack(t *testing.T) {
	v, err := Open(t.TempDir(), filepath.Join(t.TempDir(), "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.GitHub("run-a", ""); !errors.Is(err, ErrNoGitHub) {
		t.Fatalf("no token at all: %v", err)
	}
	if _, err := v.Add("Server", GitHubToken, "", serverToken); err != nil {
		t.Fatal(err)
	}
	// A run without a token of its own uses the server's, as before.
	if a, err := v.GitHub("run-plain", ""); err != nil || a.Secret != serverToken || a.Own || a.Name != "Server" || a.Kind != "personal" {
		t.Fatalf("plain run = %+v %v", a, err)
	}
	soon := time.Now().Add(150 * time.Millisecond)
	if _, err := v.SetRunToken("run-a", runTokenA, &soon); err != nil {
		t.Fatal(err)
	}
	if _, err := v.SetRunToken("run-b", runTokenB, nil); err != nil {
		t.Fatal(err)
	}
	// Each run gets its own token, never another run's.
	if a, _ := v.GitHub("run-a", ""); a.Secret != runTokenA {
		t.Fatalf("run a got %q", a.Secret)
	}
	if b, _ := v.GitHub("run-b", ""); b.Secret != runTokenB {
		t.Fatalf("run b got %q", b.Secret)
	}
	if s, _ := v.GitHub("", ""); s.Secret != serverToken {
		t.Fatalf("the server's got %q", s.Secret)
	}
	renewed := v.Renewed("run-a")
	time.Sleep(200 * time.Millisecond)
	// Expired: no secret, a typed error, and not the server's token.
	a, err := v.GitHub("run-a", "")
	var exp *TokenExpiredError
	if !errors.As(err, &exp) || a.Secret != "" || !a.Own || !exp.At.Equal(soon.UTC()) {
		t.Fatalf("expired = %+v %v", a, err)
	}
	if !v.FirstNote("run-a", "expired") || v.FirstNote("run-a", "expired") || v.FirstNote("run-plain", "expired") {
		t.Fatal("trouble is not told once per token")
	}
	select {
	case <-renewed:
		t.Fatal("renewed before a new token came")
	default:
	}
	later := time.Now().Add(time.Hour)
	if _, err := v.SetRunToken("run-a", runTokenA+"x", &later); err != nil {
		t.Fatal(err)
	}
	select {
	case <-renewed:
	case <-time.After(time.Second):
		t.Fatal("a waiter was not told of the renewal")
	}
	if a, err := v.GitHub("run-a", ""); err != nil || a.Secret != runTokenA+"x" {
		t.Fatalf("renewed = %+v %v", a, err)
	}
	if !v.FirstNote("run-a", "expired") {
		t.Fatal("a new token's trouble is not told")
	}
}

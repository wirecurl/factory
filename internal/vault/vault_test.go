package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	subToken = "sk-ant-oat01-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1234"
	apiKey   = "sk-ant-api03-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-5678"
)

func TestSecretsAreSealedAndComeBackWithTheKey(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(t.TempDir(), "vault.key")
	v, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := v.Add("Mine", ClaudeSubscription, "", "  "+subToken+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Default || c.Hint != "1234" || c.ExpiresAt == nil || c.Provider != "anthropic" {
		t.Fatalf("credential = %+v", c)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "credentials.json"))
	if strings.Contains(string(raw), "aaaaaaaa") {
		t.Fatal("the secret is stored in the clear")
	}

	again, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	got, secret, err := again.For("anthropic", "")
	if err != nil || secret != subToken || got.ID != c.ID {
		t.Fatalf("for = %+v %q %v", got, secret, err)
	}

	// Another key cannot read them, and a lost key is not replaced quietly.
	other := filepath.Join(t.TempDir(), "other.key")
	if err := os.WriteFile(other, []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, other); err == nil {
		t.Fatal("opened with the wrong key")
	}
	if _, err := Open(dir, filepath.Join(t.TempDir(), "missing.key")); err == nil {
		t.Fatal("a missing key was replaced while credentials exist")
	}
}

func TestSecretsAreCheckedAndDefaultsMove(t *testing.T) {
	v, err := Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Add("", ClaudeSubscription, "", apiKey); err == nil || !strings.Contains(err.Error(), "an Anthropic API key, not a Claude subscription") {
		t.Fatalf("an API key taken as a subscription: %v", err)
	}
	if _, err := v.Add("", AnthropicAPIKey, "", "sk-ant-api03 with spaces"); err == nil {
		t.Fatal("a secret with spaces was taken")
	}
	if _, _, err := v.For("anthropic", ""); err == nil {
		t.Fatal("a credential without any stored")
	}
	a, _ := v.Add("", ClaudeSubscription, "", subToken)
	b, _ := v.Add("Key", AnthropicAPIKey, "", apiKey)
	if a.Name != "Claude subscription" || b.Default {
		t.Fatalf("a = %+v, b = %+v", a, b)
	}
	// A run that chose b keeps it; one that chose nothing gets the default.
	if c, s, _ := v.For("anthropic", b.ID); c.ID != b.ID || s != apiKey {
		t.Fatalf("chosen = %s", c.ID)
	}
	if _, err := v.Update(b.ID, nil, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := v.Resolve("anthropic", "gone"); c.ID != b.ID {
		t.Fatalf("default = %s", c.ID)
	}
	if err := v.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := v.Resolve("anthropic", b.ID); c.ID != a.ID || !c.Default {
		t.Fatalf("after removing the default: %+v", c)
	}
	v.Used(a.ID, 200, "", map[string]string{"anthropic-ratelimit-unified-5h-utilization": "0.2"})
	if c, _ := v.Get(a.ID); c.Requests != 1 || c.Limits["anthropic-ratelimit-unified-5h-utilization"] != "0.2" {
		t.Fatalf("use = %+v", c)
	}
}

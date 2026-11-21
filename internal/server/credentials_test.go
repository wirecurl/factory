package server

import (
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/vault"
)

func TestASubscriptionIsLentOnlyToItsOwnersRuns(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	s := &Server{Auth: &auth.Passkeys{Store: st}}

	adas := vault.Credential{Name: "Ada's Max", Kind: vault.ClaudeSubscription, Owner: ada.ID}
	nobodys := vault.Credential{Name: "Old token", Kind: vault.ClaudeSubscription}
	shared := vault.Credential{Name: "Team key", Kind: vault.AnthropicAPIKey}

	for _, c := range []struct {
		cred  vault.Credential
		owner string
		ok    bool
	}{
		{adas, "Ada", true},
		{adas, "ada", true}, // names are compared as people see them
		{adas, "Bob", false},
		{adas, "", false},
		{nobodys, "Bob", true},
		{shared, "Bob", true},
	} {
		err := s.mayLend(c.cred, c.owner)
		if (err == nil) != c.ok {
			t.Errorf("%s for a run of %q: %v, want allowed=%v", c.cred.Name, c.owner, err, c.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "Ada's subscription") {
			t.Errorf("the refusal does not say whose it is: %v", err)
		}
	}
}

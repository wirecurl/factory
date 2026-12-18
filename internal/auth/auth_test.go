package auth

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"factory/internal/auth/authtest"
)

func req(host string, body []byte) *http.Request {
	r := httptest.NewRequest("POST", "http://"+host+"/", bytes.NewReader(body))
	r.Host = host
	return r
}

func TestSetupSignInAndInvite(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pk := &Passkeys{Store: st}
	const host, origin = "localhost:8080", "http://localhost:8080"
	phone := authtest.NewDevice()

	// Nobody yet: only a setup token lets someone in.
	if _, _, err := pk.BeginRegistration(req(host, nil), Intent{Kind: KindSetup, Token: "made-up", Name: "Ada"}); err != ErrBadToken {
		t.Fatalf("made-up token: %v", err)
	}
	token, _ := st.NewSetupToken()
	id, opts, err := pk.BeginRegistration(req(host, nil), Intent{Kind: KindSetup, Token: token, Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	ada, err := pk.FinishRegistration(req(host, phone.Create(t, opts, origin)), id)
	if err != nil {
		t.Fatal(err)
	}
	if ada.Role != Admin || len(ada.Passkeys) != 1 || ada.Passkeys[0].RPID != "localhost" || st.SetupValid(token) {
		t.Fatalf("after setup: %+v, token still valid %v", ada, st.SetupValid(token))
	}

	// Signing in finds the person by the passkey alone.
	id, aopts, err := pk.BeginLogin(req(host, nil))
	if err != nil {
		t.Fatal(err)
	}
	who, err := pk.FinishLogin(req(host, phone.Get(t, aopts, origin)), id)
	if err != nil || who.ID != ada.ID {
		t.Fatalf("sign in: %+v %v", who, err)
	}
	// An attempt counts once, and only at its own address.
	if _, err := pk.FinishLogin(req(host, phone.Get(t, aopts, origin)), id); err == nil {
		t.Fatal("the same attempt worked twice")
	}
	id, aopts, _ = pk.BeginLogin(req(host, nil))
	if _, err := pk.FinishLogin(req("localhost:9999", phone.Get(t, aopts, origin)), id); err == nil {
		t.Fatal("an answer for another origin was accepted")
	}

	// An invitation brings in a member, once.
	inv, itoken, err := st.NewInvite("Grace", Member, ada.ID)
	if err != nil {
		t.Fatal(err)
	}
	laptop := authtest.NewDevice()
	id, opts, err = pk.BeginRegistration(req(host, nil), Intent{Kind: KindInvite, Token: itoken})
	if err != nil {
		t.Fatal(err)
	}
	grace, err := pk.FinishRegistration(req(host, laptop.Create(t, opts, origin)), id)
	if err != nil || grace.Name != "Grace" || grace.Role != Member {
		t.Fatalf("invite: %+v %v", grace, err)
	}
	if _, ok := st.Invite(itoken); ok || len(st.Invites()) != 0 || inv.Name != "Grace" {
		t.Fatal("the invitation still works")
	}
	if _, _, err := pk.BeginRegistration(req(host, nil), Intent{Kind: KindInvite, Token: itoken}); err != ErrBadToken {
		t.Fatalf("used invitation: %v", err)
	}

	// A setup link for an existing name gives that admin a new passkey.
	token, _ = st.NewSetupToken()
	newPhone := authtest.NewDevice()
	id, opts, _ = pk.BeginRegistration(req(host, nil), Intent{Kind: KindSetup, Token: token, Name: "ada"})
	if u, err := pk.FinishRegistration(req(host, newPhone.Create(t, opts, origin)), id); err != nil || u.ID != ada.ID || len(u.Passkeys) != 2 {
		t.Fatalf("recovery: %+v %v", u, err)
	}

	// Passkeys need a secure address.
	if _, _, err := pk.BeginLogin(req("203.0.113.5:8080", nil)); err == nil || !strings.Contains(err.Error(), "IP address") {
		t.Fatalf("IP address: %v", err)
	}
	if _, _, err := pk.BeginLogin(req("factory.example.com", nil)); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("plain HTTP on a domain: %v", err)
	}
}

func TestSessionsKeysAndAdmins(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	ada, _ := st.AddUser(NewHandle(), "Ada", Admin, Passkey{ID: "p1"})
	bob, _ := st.AddUser(NewHandle(), "Bob", Member, Passkey{ID: "p2"})
	if _, err := st.AddUser(NewHandle(), " ada ", Member, Passkey{}); err == nil {
		t.Fatal("two people with one name")
	}

	tok, _ := st.NewSession(ada.ID, "test")
	if u, ok := st.BySession(tok); !ok || u.ID != ada.ID {
		t.Fatal("session")
	}
	key, secret, _ := st.NewKey(bob.ID, "CI")
	if !strings.HasPrefix(secret, "fx_") || strings.Contains(key.Hash, secret) {
		t.Fatalf("key %+v", key)
	}
	// It all survives a restart, without the secrets.
	st2, _ := Open(dir)
	if u, ok := st2.BySession(tok); !ok || u.ID != ada.ID {
		t.Fatal("session after restart")
	}
	if u, _, ok := st2.ByKey(secret); !ok || u.ID != bob.ID {
		t.Fatal("key after restart")
	}
	st2.EndSession(tok)
	if _, ok := st2.BySession(tok); ok {
		t.Fatal("signed out session still works")
	}

	if _, err := st2.SetRole(ada.ID, Member); err != ErrLastAdmin {
		t.Fatalf("demoting the last admin: %v", err)
	}
	if err := st2.RemoveUser(ada.ID); err != ErrLastAdmin {
		t.Fatalf("removing the last admin: %v", err)
	}
	if err := st2.RemovePasskey(bob.ID, "p2"); err == nil {
		t.Fatal("removed the last passkey")
	}
	if err := st2.RemoveUser(bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := st2.ByKey(secret); ok {
		t.Fatal("a removed person's key still works")
	}
}

func TestRunDefaultsAreKeptPerPerson(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	ada, _ := st.AddUser(NewHandle(), "Ada", Admin, Passkey{ID: "p1"})
	bob, _ := st.AddUser(NewHandle(), "Bob", Member, Passkey{ID: "p2"})
	cfg := map[string]string{"model": "sonnet"}
	if _, err := st.SetDefaults(ada.ID, RunDefaults{Profile: "p-careful", Config: cfg}); err != nil {
		t.Fatal(err)
	}
	cfg["model"] = "changed afterwards"
	st2, _ := Open(dir)
	if u, _ := st2.User(ada.ID); u.Defaults.Profile != "p-careful" || u.Defaults.Config["model"] != "sonnet" {
		t.Fatalf("Ada's defaults after restart: %+v", u.Defaults)
	}
	if u, _ := st2.User(bob.ID); u.Defaults.Profile != "" || u.Defaults.Config != nil {
		t.Fatalf("Bob got defaults: %+v", u.Defaults)
	}
	if u, err := st2.SetDefaults(ada.ID, RunDefaults{Config: map[string]string{}}); err != nil || u.Defaults.Profile != "" || u.Defaults.Config != nil {
		t.Fatalf("clearing: %+v, %v", u.Defaults, err)
	}
	if _, err := st2.SetDefaults("u-nobody", RunDefaults{}); err != ErrNotFound {
		t.Fatalf("defaults of nobody: %v", err)
	}
}

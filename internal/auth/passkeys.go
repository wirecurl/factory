package auth

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// Passkeys runs the passkey ceremonies: making one, and signing in with
// one. Each takes two requests; what lies between them is kept here for a
// few minutes.
type Passkeys struct {
	Store *Store

	mu    sync.Mutex
	flows map[string]*flow
}

// Kinds of registration.
const (
	KindSetup  = "setup"  // the first admin, or an admin back in, with a setup token
	KindInvite = "invite" // a new person with an invitation
	KindAdd    = "add"    // another passkey for a signed-in person
)

// Intent is what a registration is for.
type Intent struct {
	Kind   string
	Token  string // setup or invitation token
	Name   string // for setup
	UserID string // for add
}

type flow struct {
	kind    string
	session webauthn.SessionData
	rpID    string
	handle  []byte
	name    string
	role    Role
	token   string
	userID  string
	expires time.Time
}

const flowLife = 5 * time.Minute

type person struct {
	handle []byte
	name   string
	creds  []webauthn.Credential
}

func (p person) WebAuthnID() []byte                         { return p.handle }
func (p person) WebAuthnName() string                       { return p.name }
func (p person) WebAuthnDisplayName() string                { return p.name }
func (p person) WebAuthnCredentials() []webauthn.Credential { return p.creds }

func personOf(u User) person {
	p := person{handle: u.Handle, name: u.Name}
	for _, k := range u.Passkeys {
		p.creds = append(p.creds, k.Credential)
	}
	return p
}

// Secure says whether a request came over HTTPS, directly or through a
// proxy on this machine.
func Secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-Proto") == "https"
}

func hostOnly(h string) string {
	if hh, _, err := net.SplitHostPort(h); err == nil {
		return hh
	}
	return h
}

// RelyingParty is the passkey setup for the address a request came to: a
// passkey belongs to its domain.
func RelyingParty(r *http.Request) (*webauthn.WebAuthn, string, error) {
	host := strings.ToLower(r.Host)
	name := strings.TrimSuffix(hostOnly(host), ".")
	if net.ParseIP(strings.Trim(name, "[]")) != nil {
		return nil, "", fmt.Errorf("passkeys need a name, not an IP address: open this page at localhost or at the server's domain")
	}
	scheme := "http"
	if Secure(r) {
		scheme = "https"
	} else if name != "localhost" && !strings.HasSuffix(name, ".localhost") {
		return nil, "", errors.New("passkeys need HTTPS, or localhost through an SSH tunnel")
	}
	yes := true
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          name,
		RPDisplayName: "Factory",
		RPOrigins:     []string{scheme + "://" + host},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: &yes,
			UserVerification:   protocol.VerificationPreferred,
		},
		AttestationPreference: protocol.PreferNoAttestation,
	})
	return wa, name, err
}

func (p *Passkeys) put(f *flow) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.flows == nil {
		p.flows = map[string]*flow{}
	}
	now := time.Now()
	for id, x := range p.flows {
		if now.After(x.expires) {
			delete(p.flows, id)
		}
	}
	id := Secret("")
	f.expires = now.Add(flowLife)
	p.flows[id] = f
	return id
}

var errFlow = errors.New("this attempt timed out; start again")

func (p *Passkeys) take(id, rpID string) (*flow, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f := p.flows[id]
	delete(p.flows, id)
	if f == nil || time.Now().After(f.expires) || f.rpID != rpID {
		return nil, errFlow
	}
	return f, nil
}

// BeginRegistration starts making a passkey and returns the attempt's id
// and the options for the browser.
func (p *Passkeys) BeginRegistration(r *http.Request, in Intent) (string, *protocol.CredentialCreation, error) {
	wa, rpID, err := RelyingParty(r)
	if err != nil {
		return "", nil, err
	}
	f := &flow{kind: in.Kind, rpID: rpID, token: in.Token}
	var who person
	switch in.Kind {
	case KindSetup:
		if !p.Store.SetupValid(in.Token) {
			return "", nil, ErrBadToken
		}
		name, err := cleanName(in.Name)
		if err != nil {
			return "", nil, err
		}
		f.name, f.role = name, Admin
		if u, ok := p.Store.ByName(name); ok {
			// An admin who lost their passkeys comes back in.
			f.userID, who = u.ID, personOf(u)
		} else {
			f.handle = NewHandle()
			who = person{handle: f.handle, name: name}
		}
	case KindInvite:
		inv, ok := p.Store.Invite(in.Token)
		if !ok {
			return "", nil, ErrBadToken
		}
		f.name, f.role, f.handle = inv.Name, inv.Role, NewHandle()
		who = person{handle: f.handle, name: inv.Name}
	case KindAdd:
		u, ok := p.Store.User(in.UserID)
		if !ok {
			return "", nil, ErrNotFound
		}
		f.userID, who = u.ID, personOf(u)
	default:
		return "", nil, fmt.Errorf("unknown kind of registration %q", in.Kind)
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range who.creds {
		exclude = append(exclude, c.Descriptor())
	}
	opts, session, err := wa.BeginRegistration(who,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude))
	if err != nil {
		return "", nil, err
	}
	f.session = *session
	return p.put(f), opts, nil
}

// FinishRegistration checks the browser's answer, keeps the passkey, and
// returns the person it belongs to.
func (p *Passkeys) FinishRegistration(r *http.Request, id string) (User, error) {
	wa, rpID, err := RelyingParty(r)
	if err != nil {
		return User{}, err
	}
	f, err := p.take(id, rpID)
	if err != nil {
		return User{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(http.MaxBytesReader(nil, r.Body, 1<<16))
	if err != nil {
		return User{}, fmt.Errorf("the browser's answer is not readable: %w", err)
	}
	who := person{handle: f.handle, name: f.name}
	if f.userID != "" {
		u, ok := p.Store.User(f.userID)
		if !ok {
			return User{}, ErrNotFound
		}
		who = personOf(u)
	}
	cred, err := wa.CreateCredential(who, f.session, parsed)
	if err != nil {
		return User{}, fmt.Errorf("the passkey was not accepted: %w", err)
	}
	now := time.Now().UTC()
	pk := Passkey{ID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: "Passkey for " + rpID, RPID: rpID, Created: now, Credential: *cred}
	switch f.kind {
	case KindSetup:
		if !p.Store.UseSetup(f.token) {
			return User{}, ErrBadToken
		}
		if f.userID != "" {
			if err := p.Store.AddPasskey(f.userID, pk); err != nil {
				return User{}, err
			}
			u, _ := p.Store.User(f.userID)
			return u, nil
		}
		return p.Store.AddUser(f.handle, f.name, Admin, pk)
	case KindInvite:
		inv, ok := p.Store.Invite(f.token)
		if !ok || p.Store.RemoveInvite(inv.Hash) != nil {
			return User{}, ErrBadToken
		}
		return p.Store.AddUser(f.handle, inv.Name, inv.Role, pk)
	default:
		if err := p.Store.AddPasskey(f.userID, pk); err != nil {
			return User{}, err
		}
		u, _ := p.Store.User(f.userID)
		return u, nil
	}
}

// BeginLogin starts signing in. The browser offers the passkeys it has for
// this address; nobody types a name.
func (p *Passkeys) BeginLogin(r *http.Request) (string, *protocol.CredentialAssertion, error) {
	wa, rpID, err := RelyingParty(r)
	if err != nil {
		return "", nil, err
	}
	opts, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return "", nil, err
	}
	return p.put(&flow{kind: "login", rpID: rpID, session: *session}), opts, nil
}

// FinishLogin checks the browser's answer and returns who signed in.
func (p *Passkeys) FinishLogin(r *http.Request, id string) (User, error) {
	wa, rpID, err := RelyingParty(r)
	if err != nil {
		return User{}, err
	}
	f, err := p.take(id, rpID)
	if err != nil {
		return User{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(http.MaxBytesReader(nil, r.Body, 1<<16))
	if err != nil {
		return User{}, fmt.Errorf("the browser's answer is not readable: %w", err)
	}
	var who User
	cred, err := wa.ValidateDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		u, ok := p.Store.ByHandle(handle)
		if !ok {
			return nil, errors.New("this passkey belongs to nobody here any more")
		}
		who = u
		return personOf(u), nil
	}, f.session, parsed)
	if err != nil {
		return User{}, fmt.Errorf("signing in did not work: %w", err)
	}
	if cred.Authenticator.CloneWarning {
		return User{}, errors.New("this passkey's counter went backwards, which suggests a copy; sign in with another one")
	}
	p.Store.UsedPasskey(who.ID, *cred)
	return who, nil
}

// Package auth is who may use Factory: people with passkeys, their
// sessions, invitations, and API keys for programs. The first person comes
// in through a one-time setup link the server prints; everyone after
// through an invitation.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// Role is what a person may do. Members run agents; admins also change
// the settings and who may use Factory.
type Role string

const (
	Admin  Role = "admin"
	Member Role = "member"
)

func (r Role) valid() bool { return r == Admin || r == Member }

// User is a person.
type User struct {
	ID       string     `json:"id"`
	Handle   []byte     `json:"handle"` // the passkeys' user handle, random
	Name     string     `json:"name"`
	Role     Role       `json:"role"`
	Created  time.Time  `json:"created"`
	LastSeen *time.Time `json:"lastSeen,omitempty"`
	Passkeys []Passkey  `json:"passkeys"`
	// Defaults are what the person's new runs start with when the caller
	// names nothing else.
	Defaults RunDefaults `json:"defaults,omitzero"`
}

// RunDefaults are a person's choices for their new runs: a worker profile,
// and options such as the model on top of a profile's.
type RunDefaults struct {
	Profile string            `json:"profile,omitempty"`
	Config  map[string]string `json:"config,omitempty"`
}

// Passkey is one of a person's passkeys. A passkey belongs to the address
// it was made on: one made through the SSH tunnel at localhost does not
// work on the public domain, and the other way round.
type Passkey struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	RPID       string              `json:"rpId"`
	Created    time.Time           `json:"created"`
	LastUsed   *time.Time          `json:"lastUsed,omitempty"`
	Credential webauthn.Credential `json:"credential"`
}

// Session is a signed-in browser.
type Session struct {
	Hash     string    `json:"hash"`
	User     string    `json:"user"`
	Created  time.Time `json:"created"`
	Expires  time.Time `json:"expires"`
	LastSeen time.Time `json:"lastSeen"`
	Agent    string    `json:"agent"`
}

// Key is an API key: a program acting for a person.
type Key struct {
	ID       string     `json:"id"`
	Hash     string     `json:"hash"`
	User     string     `json:"user"`
	Name     string     `json:"name"`
	Hint     string     `json:"hint"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"lastUsed,omitempty"`
}

// Invite lets one person in.
type Invite struct {
	Hash    string    `json:"hash"`
	Name    string    `json:"name"`
	Role    Role      `json:"role"`
	By      string    `json:"by"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// SetupToken lets the first admin in, or an admin back in who lost their
// passkeys. The server makes one on its first start; "factory auth link"
// makes more.
type SetupToken struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

type data struct {
	Users    []*User    `json:"users"`
	Sessions []*Session `json:"sessions"`
	Keys     []*Key     `json:"keys"`
	Invites  []*Invite  `json:"invites"`
}

// Lifetimes.
const (
	SessionLife = 30 * 24 * time.Hour
	InviteLife  = 7 * 24 * time.Hour
	SetupLife   = 24 * time.Hour
)

// Errors.
var (
	ErrNotFound  = errors.New("not found")
	ErrBadToken  = errors.New("this link is not valid, or no longer: ask for a new one")
	ErrLastAdmin = errors.New("there must stay at least one admin")
)

// Store keeps people, passkeys, sessions, keys and invitations in a file;
// setup tokens in a file of their own, which the command line writes too.
type Store struct {
	path, setupPath string

	mu    sync.Mutex
	d     data
	saved time.Time
}

// Open loads the store in dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "auth.json"), setupPath: filepath.Join(dir, "setup.json")}
	b, err := os.ReadFile(s.path)
	if err == nil {
		if err := json.Unmarshal(b, &s.d); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	now := time.Now()
	s.d.Sessions = slices.DeleteFunc(s.d.Sessions, func(x *Session) bool { return now.After(x.Expires) })
	s.d.Invites = slices.DeleteFunc(s.d.Invites, func(x *Invite) bool { return now.After(x.Expires) })
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	s.saved = now
	return os.Rename(tmp, s.path)
}

// Secret makes a random token with a prefix that says what it is.
func Secret(prefix string) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

// Hash is how tokens are kept: never the token itself.
func Hash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Empty says whether nobody can sign in yet.
func (s *Store) Empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Users) == 0
}

func (s *Store) userLocked(id string) *User {
	for _, u := range s.d.Users {
		if u.ID == id {
			return u
		}
	}
	return nil
}

// User returns a person by id.
func (s *Store) User(id string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.userLocked(id); u != nil {
		return *u, true
	}
	return User{}, false
}

// ByHandle returns the person a passkey's user handle belongs to.
func (s *Store) ByHandle(handle []byte) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if string(u.Handle) == string(handle) {
			return *u, true
		}
	}
	return User{}, false
}

// ByName returns a person by name, ignoring case.
func (s *Store) ByName(name string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if strings.EqualFold(u.Name, strings.TrimSpace(name)) {
			return *u, true
		}
	}
	return User{}, false
}

// Users lists everyone, oldest first.
func (s *Store) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []User{}
	for _, u := range s.d.Users {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", errors.New("a name is needed")
	}
	if len(name) > 64 {
		return "", errors.New("the name is too long")
	}
	return name, nil
}

// NewHandle returns a user handle for a person about to be made: the
// passkey is made with it before the person exists.
func NewHandle() []byte {
	h := make([]byte, 32)
	_, _ = rand.Read(h)
	return h
}

// AddUser makes a person with their first passkey.
func (s *Store) AddUser(handle []byte, name string, role Role, pk Passkey) (User, error) {
	name, err := cleanName(name)
	if err != nil {
		return User{}, err
	}
	if !role.valid() {
		return User{}, fmt.Errorf("unknown role %q", role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if strings.EqualFold(u.Name, name) {
			return User{}, fmt.Errorf("someone is already called %s", u.Name)
		}
	}
	u := &User{ID: newID("u-"), Handle: handle, Name: name, Role: role, Created: time.Now().UTC(), Passkeys: []Passkey{pk}}
	s.d.Users = append(s.d.Users, u)
	return *u, s.saveLocked()
}

// AddPasskey gives a person another passkey.
func (s *Store) AddPasskey(userID string, pk Passkey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return ErrNotFound
	}
	u.Passkeys = append(u.Passkeys, pk)
	return s.saveLocked()
}

// UsedPasskey records a sign-in with a passkey and its new counter.
func (s *Store) UsedPasskey(userID string, cred webauthn.Credential) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return
	}
	now := time.Now().UTC()
	for i := range u.Passkeys {
		if string(u.Passkeys[i].Credential.ID) == string(cred.ID) {
			u.Passkeys[i].Credential.Authenticator = cred.Authenticator
			u.Passkeys[i].Credential.Flags = cred.Flags
			u.Passkeys[i].LastUsed = &now
		}
	}
	u.LastSeen = &now
	_ = s.saveLocked()
}

// RemovePasskey removes one of a person's passkeys, but not the last.
func (s *Store) RemovePasskey(userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return ErrNotFound
	}
	i := slices.IndexFunc(u.Passkeys, func(p Passkey) bool { return p.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	if len(u.Passkeys) == 1 {
		return errors.New("this is the last passkey; add another one first")
	}
	u.Passkeys = slices.Delete(u.Passkeys, i, i+1)
	return s.saveLocked()
}

func (s *Store) adminsLocked() int {
	n := 0
	for _, u := range s.d.Users {
		if u.Role == Admin {
			n++
		}
	}
	return n
}

// SetRole changes what a person may do.
func (s *Store) SetRole(userID string, role Role) (User, error) {
	if !role.valid() {
		return User{}, fmt.Errorf("unknown role %q", role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return User{}, ErrNotFound
	}
	if u.Role == Admin && role != Admin && s.adminsLocked() == 1 {
		return User{}, ErrLastAdmin
	}
	u.Role = role
	return *u, s.saveLocked()
}

// SetDefaults replaces what the person's new runs start with.
func (s *Store) SetDefaults(userID string, d RunDefaults) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return User{}, ErrNotFound
	}
	d.Config = maps.Clone(d.Config)
	if len(d.Config) == 0 {
		d.Config = nil
	}
	u.Defaults = d
	return *u, s.saveLocked()
}

// RemoveUser removes a person with their sessions and keys.
func (s *Store) RemoveUser(userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.userLocked(userID)
	if u == nil {
		return ErrNotFound
	}
	if u.Role == Admin && s.adminsLocked() == 1 {
		return ErrLastAdmin
	}
	s.d.Users = slices.DeleteFunc(s.d.Users, func(x *User) bool { return x.ID == userID })
	s.d.Sessions = slices.DeleteFunc(s.d.Sessions, func(x *Session) bool { return x.User == userID })
	s.d.Keys = slices.DeleteFunc(s.d.Keys, func(x *Key) bool { return x.User == userID })
	return s.saveLocked()
}

// NewSession signs a person in and returns the session's token.
func (s *Store) NewSession(userID, agent string) (string, error) {
	token := Secret("fxs_")
	now := time.Now().UTC()
	if len(agent) > 200 {
		agent = agent[:200]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Sessions = append(s.d.Sessions, &Session{Hash: Hash(token), User: userID, Created: now, Expires: now.Add(SessionLife), LastSeen: now, Agent: agent})
	return token, s.saveLocked()
}

// EndSession signs a browser out.
func (s *Store) EndSession(token string) {
	h := Hash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Sessions = slices.DeleteFunc(s.d.Sessions, func(x *Session) bool { return x.Hash == h })
	_ = s.saveLocked()
}

// BySession returns the person a session token belongs to. A session in
// use stays alive.
func (s *Store) BySession(token string) (User, bool) {
	h := Hash(token)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.d.Sessions {
		if x.Hash != h || now.After(x.Expires) {
			continue
		}
		u := s.userLocked(x.User)
		if u == nil {
			return User{}, false
		}
		if now.Sub(x.LastSeen) > time.Minute {
			x.LastSeen, x.Expires = now, now.Add(SessionLife)
			u.LastSeen = &now
			_ = s.saveLocked()
		}
		return *u, true
	}
	return User{}, false
}

// NewKey makes an API key for a person and returns it with its secret,
// which is shown this once.
func (s *Store) NewKey(userID, name string) (Key, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return Key{}, "", err
	}
	secret := Secret("fx_")
	k := &Key{ID: newID("k-"), Hash: Hash(secret), User: userID, Name: name, Hint: secret[len(secret)-4:], Created: time.Now().UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userLocked(userID) == nil {
		return Key{}, "", ErrNotFound
	}
	s.d.Keys = append(s.d.Keys, k)
	return *k, secret, s.saveLocked()
}

// Keys lists a person's API keys.
func (s *Store) Keys(userID string) []Key {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Key{}
	for _, k := range s.d.Keys {
		if k.User == userID {
			out = append(out, *k)
		}
	}
	return out
}

// RemoveKey revokes an API key of a person.
func (s *Store) RemoveKey(userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.d.Keys)
	s.d.Keys = slices.DeleteFunc(s.d.Keys, func(k *Key) bool { return k.ID == id && k.User == userID })
	if len(s.d.Keys) == n {
		return ErrNotFound
	}
	return s.saveLocked()
}

// ByKey returns the person an API key acts for.
func (s *Store) ByKey(secret string) (User, Key, bool) {
	h := Hash(secret)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.d.Keys {
		if k.Hash != h {
			continue
		}
		u := s.userLocked(k.User)
		if u == nil {
			return User{}, Key{}, false
		}
		if k.LastUsed == nil || now.Sub(*k.LastUsed) > time.Minute {
			k.LastUsed = &now
			_ = s.saveLocked()
		}
		return *u, *k, true
	}
	return User{}, Key{}, false
}

// NewInvite makes an invitation and returns its token.
func (s *Store) NewInvite(name string, role Role, by string) (Invite, string, error) {
	name, err := cleanName(name)
	if err != nil {
		return Invite{}, "", err
	}
	if !role.valid() {
		return Invite{}, "", fmt.Errorf("unknown role %q", role)
	}
	if _, taken := s.ByName(name); taken {
		return Invite{}, "", fmt.Errorf("someone is already called %s", name)
	}
	token := Secret("fxi_")
	now := time.Now().UTC()
	inv := &Invite{Hash: Hash(token), Name: name, Role: role, By: by, Created: now, Expires: now.Add(InviteLife)}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Invites = append(s.d.Invites, inv)
	return *inv, token, s.saveLocked()
}

// Invites lists open invitations.
func (s *Store) Invites() []Invite {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Invite{}
	now := time.Now()
	for _, x := range s.d.Invites {
		if now.Before(x.Expires) {
			out = append(out, *x)
		}
	}
	return out
}

// Invite returns the open invitation of a token.
func (s *Store) Invite(token string) (Invite, bool) {
	h := Hash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.d.Invites {
		if x.Hash == h && time.Now().Before(x.Expires) {
			return *x, true
		}
	}
	return Invite{}, false
}

// RemoveInvite revokes or uses up an invitation by its hash.
func (s *Store) RemoveInvite(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.d.Invites)
	s.d.Invites = slices.DeleteFunc(s.d.Invites, func(x *Invite) bool { return x.Hash == hash })
	if len(s.d.Invites) == n {
		return ErrNotFound
	}
	return s.saveLocked()
}

func (s *Store) loadSetup() []SetupToken {
	var list []SetupToken
	if b, err := os.ReadFile(s.setupPath); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	now := time.Now()
	return slices.DeleteFunc(list, func(t SetupToken) bool { return now.After(t.Expires) })
}

func (s *Store) saveSetup(list []SetupToken) error {
	b, _ := json.MarshalIndent(list, "", "  ")
	return os.WriteFile(s.setupPath, b, 0o600)
}

// NewSetupToken makes a setup token. It is kept in a file, so the command
// line can make one while the server runs.
func (s *Store) NewSetupToken() (string, error) {
	token := Secret("fxsetup_")
	s.mu.Lock()
	defer s.mu.Unlock()
	list := append(s.loadSetup(), SetupToken{Hash: Hash(token), Expires: time.Now().UTC().Add(SetupLife)})
	return token, s.saveSetup(list)
}

// SetupValid says whether a setup token can be used.
func (s *Store) SetupValid(token string) bool {
	h := Hash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.loadSetup(), func(t SetupToken) bool { return t.Hash == h })
}

// UseSetup uses a setup token up.
func (s *Store) UseSetup(token string) bool {
	h := Hash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.loadSetup()
	n := len(list)
	list = slices.DeleteFunc(list, func(t SetupToken) bool { return t.Hash == h })
	if len(list) == n {
		return false
	}
	_ = s.saveSetup(list)
	return true
}

// HasSetup says whether an unused setup token exists.
func (s *Store) HasSetup() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.loadSetup()) > 0
}

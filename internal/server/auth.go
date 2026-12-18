package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"factory/internal/auth"
)

const sessionCookie = "factory_session"

type userKey struct{}

// UserFrom returns the person a request is made by.
func UserFrom(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(userKey{}).(auth.User)
	return u, ok
}

// adminOnly says whether a request changes something only admins may:
// settings, credentials, hosts, profiles, updates and who may use Factory.
func adminOnly(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/users") || p == "/api/hosts/tokens" || strings.HasPrefix(p, "/api/webhooks") {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return false
	}
	for _, pre := range []string{"/api/settings", "/api/server", "/api/domains", "/api/hosts", "/api/credentials",
		"/api/egress", "/api/profiles", "/api/library", "/api/gc", "/api/images", "/api/git", "/api/update"} {
		if p == pre || strings.HasPrefix(p, pre+"/") {
			return true
		}
	}
	return false
}

// sameOrigin is the check against other sites making a signed-in browser
// send requests: a browser always says where a request comes from.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// who finds the person behind a request: an API key in the Authorization
// header, or a session cookie. cookie says which.
func (s *Server) who(r *http.Request) (u auth.User, cookie, ok bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		u, _, ok = s.Auth.Store.ByKey(strings.TrimPrefix(h, "Bearer "))
		return u, false, ok
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		u, ok = s.Auth.Store.BySession(c.Value)
		return u, true, ok
	}
	return auth.User{}, false, false
}

// guard lets only signed-in people and API keys use the API. The page,
// its files and the documentation are open: the page asks to sign in.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Auth == nil || !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/auth/") {
			next.ServeHTTP(w, r)
			return
		}
		u, cookie, ok := s.who(r)
		switch {
		case !ok:
			fail(w, http.StatusUnauthorized, "sign in first")
			return
		case cookie && r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r):
			fail(w, http.StatusForbidden, "this request comes from another site")
			return
		case adminOnly(r) && u.Role != auth.Admin:
			fail(w, http.StatusForbidden, "only admins may do this")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

func (s *Server) authRoutes(mux *http.ServeMux) {
	if s.Auth == nil {
		return
	}
	mux.HandleFunc("GET /api/auth/state", s.authState)
	mux.HandleFunc("GET /api/auth/invite", s.inviteInfo)
	mux.HandleFunc("POST /api/auth/register/begin", s.registerBegin)
	mux.HandleFunc("POST /api/auth/register/finish", s.registerFinish)
	mux.HandleFunc("POST /api/auth/login/begin", s.loginBegin)
	mux.HandleFunc("POST /api/auth/login/finish", s.loginFinish)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("PUT /api/me/defaults", s.putDefaults)
	mux.HandleFunc("DELETE /api/me/passkeys/{id}", s.removePasskey)
	mux.HandleFunc("POST /api/me/keys", s.newKey)
	mux.HandleFunc("DELETE /api/me/keys/{id}", s.removeKey)
	mux.HandleFunc("GET /api/people", s.listPeople)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("POST /api/users/invites", s.newInvite)
	mux.HandleFunc("DELETE /api/users/invites/{hash}", s.removeInvite)
	mux.HandleFunc("PATCH /api/users/{id}", s.updateUser)
	mux.HandleFunc("DELETE /api/users/{id}", s.removeUser)
}

// UserView is a person without their passkeys' keys.
type UserView struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Role     auth.Role        `json:"role"`
	Created  time.Time        `json:"created"`
	LastSeen *time.Time       `json:"lastSeen,omitempty"`
	Passkeys []PasskeyView    `json:"passkeys"`
	Defaults auth.RunDefaults `json:"defaults,omitzero"`
}

type PasskeyView struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	RPID     string     `json:"rpId"`
	Created  time.Time  `json:"created"`
	LastUsed *time.Time `json:"lastUsed,omitempty"`
	Synced   bool       `json:"synced"` // backed up, as passkeys in a password manager are
}

func viewOf(u auth.User) UserView {
	v := UserView{ID: u.ID, Name: u.Name, Role: u.Role, Created: u.Created, LastSeen: u.LastSeen, Passkeys: []PasskeyView{}, Defaults: u.Defaults}
	for _, p := range u.Passkeys {
		v.Passkeys = append(v.Passkeys, PasskeyView{ID: p.ID, Name: p.Name, RPID: p.RPID, Created: p.Created, LastUsed: p.LastUsed,
			Synced: p.Credential.Flags.BackupState})
	}
	return v
}

func (s *Server) authState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"needsSetup": s.Auth.Store.Empty()}
	if u, _, ok := s.who(r); ok {
		out["user"] = viewOf(u)
	}
	if _, rpID, err := auth.RelyingParty(r); err != nil {
		out["passkeyProblem"] = err.Error()
	} else {
		out["rpId"] = rpID
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) inviteInfo(w http.ResponseWriter, r *http.Request) {
	inv, ok := s.Auth.Store.Invite(r.URL.Query().Get("token"))
	if !ok {
		fail(w, http.StatusNotFound, auth.ErrBadToken.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": inv.Name, "role": inv.Role, "expires": inv.Expires})
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, u auth.User) error {
	token, err := s.Auth.Store.NewSession(u.ID, r.UserAgent())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: auth.Secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(auth.SessionLife.Seconds())})
	return nil
}

func authStatus(err error) int {
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, auth.ErrBadToken):
		return http.StatusForbidden
	}
	return http.StatusBadRequest
}

// registerBegin starts making a passkey: with a setup token, with an
// invitation, or for the signed-in person.
func (s *Server) registerBegin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string `json:"kind"`
		Token string `json:"token"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	in := auth.Intent{Kind: body.Kind, Token: body.Token, Name: body.Name}
	if body.Kind == auth.KindAdd {
		u, cookie, ok := s.who(r)
		if !ok || (cookie && !sameOrigin(r)) {
			fail(w, http.StatusUnauthorized, "sign in first")
			return
		}
		in.UserID = u.ID
	}
	id, opts, err := s.Auth.BeginRegistration(r, in)
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flow": id, "options": opts})
}

func (s *Server) registerFinish(w http.ResponseWriter, r *http.Request) {
	u, err := s.Auth.FinishRegistration(r, r.URL.Query().Get("flow"))
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	if _, _, signedIn := s.who(r); !signedIn {
		if err := s.setSession(w, r, u); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, viewOf(u))
}

func (s *Server) loginBegin(w http.ResponseWriter, r *http.Request) {
	id, opts, err := s.Auth.BeginLogin(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flow": id, "options": opts})
}

func (s *Server) loginFinish(w http.ResponseWriter, r *http.Request) {
	u, err := s.Auth.FinishLogin(r, r.URL.Query().Get("flow"))
	if err != nil {
		fail(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err := s.setSession(w, r, u); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, viewOf(u))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Auth.Store.EndSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	u, _ = s.Auth.Store.User(u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": viewOf(u), "keys": s.Auth.Store.Keys(u.ID)})
}

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if err := s.Auth.Store.RemovePasskey(u.ID, r.PathValue("id")); err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) newKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	u, _ := UserFrom(r.Context())
	k, secret, err := s.Auth.Store.NewKey(u.ID, body.Name)
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": k, "secret": secret})
}

func (s *Server) removeKey(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if err := s.Auth.Store.RemoveKey(u.ID, r.PathValue("id")); err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Person is someone who may use the server, as everyone may see them: to
// add them to a project.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) listPeople(w http.ResponseWriter, r *http.Request) {
	out := []Person{}
	for _, u := range s.Auth.Store.Users() {
		out = append(out, Person{ID: u.ID, Name: u.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users := []UserView{}
	for _, u := range s.Auth.Store.Users() {
		users = append(users, viewOf(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "invites": s.Auth.Store.Invites()})
}

func (s *Server) newInvite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string    `json:"name"`
		Role auth.Role `json:"role"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if body.Role == "" {
		body.Role = auth.Member
	}
	u, _ := UserFrom(r.Context())
	inv, token, err := s.Auth.Store.NewInvite(body.Name, body.Role, u.Name)
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv, "token": token})
}

func (s *Server) removeInvite(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.Store.RemoveInvite(r.PathValue("hash")); err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role auth.Role `json:"role"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	u, err := s.Auth.Store.SetRole(r.PathValue("id"), body.Role)
	if err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, viewOf(u))
}

func (s *Server) removeUser(w http.ResponseWriter, r *http.Request) {
	if me, _ := UserFrom(r.Context()); me.ID == r.PathValue("id") {
		fail(w, http.StatusBadRequest, "you cannot remove yourself")
		return
	}
	if err := s.Auth.Store.RemoveUser(r.PathValue("id")); err != nil {
		fail(w, authStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"factory/internal/egress"
	"factory/internal/images"
	"factory/internal/repo"
)

// Config is the part of the server's setup that can change while it runs,
// from the web interface. Listen addresses are not part of it; they need a
// restart.
type Config struct {
	// LinkPublic is the address hosts use to reach the link port; it goes
	// into join commands.
	LinkPublic string `json:"linkPublic"`
	// PreviewDomain is the domain previews are published under, possibly
	// with a port; PreviewScheme is http or https.
	PreviewDomain string `json:"previewDomain"`
	PreviewScheme string `json:"previewScheme"`
	// Egress says where sandboxes may connect besides the model APIs.
	Egress egress.Policy `json:"egress"`
	// Web is Factory's own HTTPS.
	Web WebConfig `json:"web"`
	// Git is how runs work with GitHub.
	Git GitConfig `json:"git"`
	// Updates is how the server follows Factory's releases.
	Updates UpdatesConfig `json:"updates"`
	// Setups are what repositories' images add to the sandbox image, by
	// repository (owner/name, in lower case).
	Setups map[string]images.Setup `json:"setups,omitempty"`
	// AppQuiet are the repositories (owner/name, in lower case) whose runs
	// do not ask what to do when the repository has no factory.yml.
	AppQuiet map[string]bool `json:"appQuiet,omitempty"`
}

// UpdatesConfig is how the server follows Factory's releases.
type UpdatesConfig struct {
	// Channel is "stable" for the tagged releases or "dev" for the build
	// of the latest commit on main; "" is stable.
	Channel string `json:"channel,omitempty"`
	// Auto updates by itself, once no sandbox on the server's machine is
	// in a turn.
	Auto bool `json:"auto,omitempty"`
}

// GitConfig is how runs work with GitHub repositories.
type GitConfig struct {
	// Credential is the vault's GitHub token: Git requests for a run's
	// repository and pull requests use it.
	Credential string `json:"credential,omitempty"`
	// Login, UserID and UserName are the token's GitHub account, as of
	// when it was added.
	Login    string `json:"login,omitempty"`
	UserID   int64  `json:"userId,omitempty"`
	UserName string `json:"userName,omitempty"`
	// AuthorName and AuthorEmail are who runs commit as; empty uses the
	// token's account and its no-reply address.
	AuthorName  string `json:"authorName,omitempty"`
	AuthorEmail string `json:"authorEmail,omitempty"`
	// BranchPrefix starts the name of every run's branch; the run's id
	// follows. Empty means DefaultBranchPrefix.
	BranchPrefix string `json:"branchPrefix"`
	// AnyBranch lets agents push to any branch of their run's repository,
	// not only the run's own.
	AnyBranch bool `json:"anyBranch,omitempty"`
	// Ready opens pull requests ready for review; otherwise they start as
	// drafts, unless asked otherwise.
	Ready bool `json:"ready,omitempty"`
}

// Branch is the name of a run's branch.
func (g GitConfig) Branch(runID string) string {
	p := g.BranchPrefix
	if p == "" {
		p = DefaultBranchPrefix
	}
	return p + runID
}

// DefaultBranchPrefix is what run branches start with on a new server.
const DefaultBranchPrefix = "factory/"

// WebConfig is Factory's own HTTPS: certificates from Let's Encrypt, served on
// ports 443 and 80, for the interface's domain and for the previews.
type WebConfig struct {
	HTTPS bool `json:"https"`
	// Domain is the interface's domain, e.g. factory.example.com. Its
	// certificate is proven over HTTP, so it needs no DNS token.
	Domain string `json:"domain"`
	// DNSCredential is the vault's DNS provider token, which sets the TXT
	// record for the previews' wildcard certificate.
	DNSCredential string `json:"dnsCredential,omitempty"`
	// Email is told to Let's Encrypt; it is optional.
	Email string `json:"email"`
	// Staging uses Let's Encrypt's test authority, whose certificates
	// browsers do not trust, but which has generous limits for trying.
	Staging bool `json:"staging"`
}

var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

var domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:[0-9]{1,5})?$`)

func (c Config) validate() error {
	if _, _, err := net.SplitHostPort(c.LinkPublic); err != nil {
		return fmt.Errorf("join address: want host:port, got %q", c.LinkPublic)
	}
	if c.PreviewDomain != "" && !domainPattern.MatchString(c.PreviewDomain) {
		return fmt.Errorf("preview domain: %q is not a domain name", c.PreviewDomain)
	}
	if c.PreviewScheme != "http" && c.PreviewScheme != "https" {
		return errors.New("preview scheme: http or https")
	}
	if c.Web.Domain != "" && !hostPattern.MatchString(c.Web.Domain) {
		return fmt.Errorf("interface domain: %q is not a domain name", c.Web.Domain)
	}
	preview := stripPort(c.PreviewDomain)
	if c.Web.Domain != "" && preview != "" && (c.Web.Domain == preview || strings.HasSuffix(c.Web.Domain, "."+preview)) {
		return errors.New("the interface needs a domain apart from the preview domain, or previews could reach its cookies")
	}
	if c.Web.HTTPS && c.Web.DNSCredential != "" && c.PreviewDomain != preview {
		return errors.New("preview domain: with HTTPS from Factory it has no port")
	}
	if c.Web.Email != "" && !strings.Contains(c.Web.Email, "@") {
		return fmt.Errorf("email: %q is not an address", c.Web.Email)
	}
	if p := c.Git.BranchPrefix; p != "" && !repo.ValidBranch(p+"x") {
		return fmt.Errorf("branch prefix: %q cannot start a branch name", p)
	}
	if ch := c.Updates.Channel; ch != "" && ch != "stable" && ch != "dev" {
		return fmt.Errorf("update channel: stable or dev, not %q", ch)
	}
	if c.Git.AuthorEmail != "" && !strings.Contains(c.Git.AuthorEmail, "@") {
		return fmt.Errorf("commit email: %q is not an address", c.Git.AuthorEmail)
	}
	if (c.Git.AuthorName == "") != (c.Git.AuthorEmail == "") {
		return errors.New("commit author: give both a name and an address, or neither")
	}
	for repo, s := range c.Setups {
		if err := s.Validate(); err != nil {
			return fmt.Errorf("setup of %s: %w", repo, err)
		}
	}
	return c.Egress.Validate()
}

// ConfigStore keeps the config in a file. Values from the command line
// apply until the interface changes them.
type ConfigStore struct {
	path string
	mu   sync.Mutex
	c    Config
	set  bool // changed in the interface
}

func LoadConfig(path string, initial Config) *ConfigStore {
	if initial.Egress.Allow == nil {
		initial.Egress.Allow = slices.Clone(egress.DefaultAllow)
	}
	s := &ConfigStore{path: path, c: initial}
	if b, err := os.ReadFile(path); err == nil {
		var c Config
		if json.Unmarshal(b, &c) == nil && c.validate() == nil {
			// A config from before there was a policy gets the default.
			if c.Egress.Allow == nil {
				c.Egress.Allow = initial.Egress.Allow
			}
			s.c, s.set = c, true
		}
	}
	return s
}

func (s *ConfigStore) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c
}

func (s *ConfigStore) Put(c Config) error {
	c.LinkPublic = strings.TrimSpace(c.LinkPublic)
	allow := []string{}
	for _, a := range c.Egress.Allow {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" && !slices.Contains(allow, a) {
			allow = append(allow, a)
		}
	}
	c.Egress.Allow = allow
	c.PreviewDomain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.PreviewDomain), "."))
	c.Web.Domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.Web.Domain), "."))
	c.Web.Email = strings.TrimSpace(c.Web.Email)
	if err := c.validate(); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.c, s.set = c, true
	s.mu.Unlock()
	return nil
}

func (s *Server) putConfigServer(w http.ResponseWriter, r *http.Request) {
	var c Config
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&c); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	// Changed on their own pages.
	old := s.Config.Get()
	c.Egress, c.Web = old.Egress, old.Web
	if err := s.Config.Put(c); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// Another channel has other releases: look at once.
	if s.Updates != nil && c.Updates.Channel != old.Updates.Channel {
		_ = s.Updates.Check(r.Context())
	}
	s.getServer(w, r)
}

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
}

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
	c.Egress = s.Config.Get().Egress // changed on its own page
	if err := s.Config.Put(c); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.getServer(w, r)
}

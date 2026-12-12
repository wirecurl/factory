// Package egress is the only way out of a sandbox. On a host, the Gateway
// listens on the sandboxes' network and passes everything on over the
// host's egress connection to the central server. There, the Exit puts the
// real credential into requests to the model APIs and lets other traffic
// through only to allowed destinations. Sandboxes hold placeholders, never
// secrets.
package egress

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/net/publicsuffix"
)

// Policy says where sandboxes may connect, besides the model APIs.
type Policy struct {
	// Open lets sandboxes reach any public address on ports 80 and 443.
	Open bool `json:"open"`
	// Allow lists destinations: "example.com", "*.example.com" for its
	// subdomains, either with ":port" for another port than 80 and 443.
	Allow []string `json:"allow"`
}

// DefaultAllow is what a new server allows: code hosting and the package
// registries of common languages.
var DefaultAllow = []string{
	"github.com", "*.github.com", "*.githubusercontent.com",
	"gitlab.com", "*.gitlab.com", "bitbucket.org",
	"registry.npmjs.org", "registry.yarnpkg.com", "*.npmjs.org",
	"pypi.org", "files.pythonhosted.org",
	"proxy.golang.org", "sum.golang.org", "storage.googleapis.com",
	"crates.io", "index.crates.io", "static.crates.io",
	"rubygems.org", "repo.maven.apache.org", "repo1.maven.org",
	// Browsers for Playwright, which interface checks use.
	"cdn.playwright.dev", "playwright.azureedge.net", "playwright.download.prss.microsoft.com",
	// Container images, for the Compose services of sandboxes with Docker
	// inside: Docker Hub, whose registry sends the layers from CDNs, and
	// GitHub's registry, whose layers come from *.githubusercontent.com.
	"registry-1.docker.io", "auth.docker.io",
	"production.cloudfront.docker.com", "production.cloudflare.docker.com",
	"docker-images-prod.6aa30f8b08e16409b46e0173d6de2f56.r2.cloudflarestorage.com",
	"ghcr.io",
	// The package mirrors of the Linux distributions images build on.
	"dl-cdn.alpinelinux.org", "deb.debian.org", "security.debian.org",
	// Language versions a repository pins, which mise and uv install: the
	// list of versions and Node.js; Python comes from GitHub.
	"mise-versions.jdx.dev", "nodejs.org",
}

// Validate checks the patterns.
func (p Policy) Validate() error {
	for _, a := range p.Allow {
		if _, _, err := parsePattern(a); err != nil {
			return err
		}
	}
	return nil
}

func parsePattern(a string) (host string, port int, err error) {
	host = strings.ToLower(strings.TrimSpace(a))
	if h, ps, err := net.SplitHostPort(host); err == nil {
		p, perr := strconv.Atoi(ps)
		if perr != nil || p < 1 || p > 65535 {
			return "", 0, fmt.Errorf("%q: bad port", a)
		}
		host, port = h, p
	}
	name := strings.TrimPrefix(host, "*.")
	if name == "" || strings.ContainsAny(name, "*/ ") || !strings.Contains(name, ".") {
		return "", 0, fmt.Errorf("%q is not a host name; use example.com or *.example.com", a)
	}
	return host, port, nil
}

// Check is Validate for a policy people enter: an address must also be
// public, as the dialer would refuse it anyway. A policy read from disk is
// only validated, so an old entry cannot cost the server its config.
func (p Policy) Check() error {
	for _, a := range p.Allow {
		if _, err := CheckPattern(a); err != nil {
			return err
		}
	}
	return nil
}

// CheckPattern checks an entry people enter for the allowlist, refusing an
// address that is not public or a wildcard over an address, and returns it
// as the allowlist keeps it.
func CheckPattern(a string) (string, error) {
	if strings.Contains(a, "/") {
		return "", fmt.Errorf("%q is not a host name; use example.com, *.example.com or example.com:8443", a)
	}
	host, port, err := parsePattern(a)
	if err != nil {
		return "", err
	}
	host = strings.TrimSuffix(host, ".")
	name := strings.TrimPrefix(host, "*.")
	if ip, err := netip.ParseAddr(name); err == nil && (name != host || !Public(ip)) {
		return "", fmt.Errorf("%q is not a public address", a)
	}
	if port != 0 {
		return net.JoinHostPort(host, strconv.Itoa(port)), nil
	}
	return host, nil
}

// MaxRunAllow bounds the destinations allowed for one run, and MaxAsked the
// questions a run has open at a time, so a sandbox that tries a thousand
// names does not bury its run in them.
const (
	MaxRunAllow = 20
	MaxAsked    = 10
)

// RunPattern checks an entry allowed for a single run and returns it in the
// form the allowlist keeps. Besides what the policy takes, a wildcard must
// stand below a registrable domain: *.example.com, not *.com or *.co.uk.
func RunPattern(a string) (string, error) {
	p, err := CheckPattern(a)
	if err != nil {
		return "", err
	}
	if name, ok := strings.CutPrefix(p, "*."); ok {
		if h, _, err := net.SplitHostPort(name); err == nil {
			name = h
		}
		if _, err := publicsuffix.EffectiveTLDPlusOne(name); err != nil {
			return "", fmt.Errorf("%q covers a whole public suffix; name a domain below it", a)
		}
	}
	return p, nil
}

// ErrRunFull means a run would have more destinations of its own than it
// may.
var ErrRunFull = fmt.Errorf("a run may have at most %d destinations of its own", MaxRunAllow)

// RunPatterns checks the destinations allowed for a new run and returns
// them as the allowlist keeps them, each once.
func RunPatterns(list []string) ([]string, error) {
	var out []string
	for _, a := range list {
		p, err := RunPattern(a)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > MaxRunAllow {
		return nil, ErrRunFull
	}
	return out, nil
}

// Permits says whether a sandbox may connect to host:port.
func (p Policy) Permits(host string, port int) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	web := port == 80 || port == 443
	if p.Open && web {
		return true
	}
	for _, a := range p.Allow {
		pat, pport, err := parsePattern(a)
		if err != nil {
			continue
		}
		if pport != 0 && pport != port || pport == 0 && !web {
			continue
		}
		if s, ok := strings.CutPrefix(pat, "*."); ok {
			if strings.HasSuffix(host, "."+s) {
				return true
			}
		} else if host == pat {
			return true
		}
	}
	return false
}

// Pattern returns the allowlist entry that permits exactly host:port, or ""
// when host is not something the allowlist can name, such as an IPv6
// address or one that is not public.
func Pattern(host string, port int) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	p := host
	if port != 80 && port != 443 {
		p = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if c, err := CheckPattern(p); err != nil || strings.HasPrefix(c, "*.") {
		return ""
	}
	return p
}

// ErrPrivate means a destination resolved to an address that is not on the
// public internet, such as the server's own loopback or its local network.
var ErrPrivate = errors.New("the destination is not a public address")

// publicOnly refuses connections to addresses that are not public. It runs
// on the address actually dialed, after name resolution, so a name that
// resolves to 127.0.0.1 cannot reach the server itself.
func publicOnly(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !Public(ap.Addr()) {
		return ErrPrivate
	}
	return nil
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Public reports whether an address is on the public internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsGlobalUnicast() && !a.IsPrivate() && !cgnat.Contains(a)
}

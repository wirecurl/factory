package certs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"factory/internal/egress"
)

// Lookup is what public DNS says about a name Factory needs.
type Lookup struct {
	Name string `json:"name"` // as shown: factory.example.com or *.preview.example.net
	For  string `json:"for"`
	// Addrs are the addresses public DNS answers with; Server are this
	// server's own public addresses.
	Addrs  []string `json:"addrs"`
	Server []string `json:"server"`
	OK     bool     `json:"ok"`
	Text   string   `json:"text"`
}

// Resolvers are the public DNS servers lookups ask, the way the
// certificate authority and visitors see the records, not this machine's
// cache.
var Resolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}

func resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		var err error
		for _, r := range Resolvers {
			var c net.Conn
			if c, err = d.DialContext(ctx, network, r); err == nil {
				return c, nil
			}
		}
		return nil, err
	}}
}

// PublicAddrs are the public addresses of this machine's interfaces.
func PublicAddrs() []netip.Addr {
	var out []netip.Addr
	ifs, _ := net.InterfaceAddrs()
	for _, a := range ifs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok && egress.Public(ip.Unmap()) {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}

// CheckName looks name up in public DNS and compares the answer with own.
// With wildcard, it asks for a random name under it, which only a wildcard
// record answers.
func CheckName(ctx context.Context, name, purpose string, wildcard bool, own []netip.Addr) Lookup {
	l := Lookup{Name: name, For: purpose, Addrs: []string{}, Server: []string{}}
	ask := name
	if wildcard {
		l.Name = "*." + name
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		ask = "factory-check-" + hex.EncodeToString(b) + "." + name
	}
	for _, a := range own {
		l.Server = append(l.Server, a.String())
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := resolver().LookupNetIP(ctx, "ip", ask)
	record := "an A record"
	if wildcard {
		record = "a wildcard A record for " + l.Name
	}
	if len(own) > 0 {
		record += " pointing at " + strings.Join(l.Server, " and ")
	}
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr) && (dnsErr.IsNotFound || dnsErr.IsTemporary && len(addrs) == 0 && !dnsErr.IsTimeout):
		l.Text = fmt.Sprintf("Not in DNS yet. Add %s.", record)
		return l
	case err != nil:
		l.Text = "The lookup failed: " + err.Error()
		return l
	}
	var foreign []string
	ours := false
	for _, a := range addrs {
		a = a.Unmap()
		l.Addrs = append(l.Addrs, a.String())
		if slices.Contains(own, a) {
			ours = true
		} else {
			foreign = append(foreign, a.String())
		}
	}
	switch {
	case len(own) == 0:
		l.OK = true
		l.Text = "Resolves to " + strings.Join(l.Addrs, ", ") + ". This server cannot tell its own public address, so check that this is it."
	case ours && len(foreign) == 0:
		l.OK = true
		l.Text = "Points at this server."
	case ours:
		l.Text = "Also points at " + strings.Join(foreign, ", ") + ", which is not this server. Remove that record, or certificates and visitors may end up there."
	default:
		l.Text = "Points at " + strings.Join(l.Addrs, ", ") + ", not at this server. Point it at " + strings.Join(l.Server, " and ") + "."
	}
	return l
}

// SameSite says whether two domains belong to the same registrable domain,
// such as app.example.com and preview.example.com. Then pages on one can set
// cookies for the other.
func SameSite(a, b string) bool {
	ra, err1 := publicsuffix.EffectiveTLDPlusOne(strings.TrimSuffix(a, "."))
	rb, err2 := publicsuffix.EffectiveTLDPlusOne(strings.TrimSuffix(b, "."))
	return err1 == nil && err2 == nil && ra == rb
}

// Package clientip resolves the real client IP of a request, trusting the
// X-Forwarded-For / X-Real-IP headers only when the direct peer is a configured
// trusted proxy. A request that arrives straight from an untrusted peer keeps
// that peer's address, so a client cannot spoof its IP to evade per-IP rate
// limits or forge the address recorded in the audit log.
package clientip

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Trusted is a set of proxy networks whose forwarding headers are believed.
type Trusted struct {
	prefixes []netip.Prefix
}

// NewTrusted parses CIDRs and bare IPs (a bare IP becomes a /32 or /128).
// Unparseable entries are skipped. An empty set trusts no forwarding headers.
func NewTrusted(entries []string) Trusted {
	var t Trusted
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			t.prefixes = append(t.prefixes, p)
			continue
		}
		if a, err := netip.ParseAddr(e); err == nil {
			t.prefixes = append(t.prefixes, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return t
}

func (t Trusted) trusts(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	a = a.Unmap()
	for _, p := range t.prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Resolve returns the client address for r. When the direct peer is trusted it
// walks X-Forwarded-For right-to-left for the first untrusted hop (the real
// client); otherwise it returns the peer and ignores all forwarding headers.
func (t Trusted) Resolve(r *http.Request) netip.Addr {
	peer := parseAddr(r.RemoteAddr)
	if !t.trusts(peer) {
		return peer
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if a, err := netip.ParseAddr(strings.TrimSpace(parts[i])); err == nil {
				if !t.trusts(a) {
					return a
				}
			}
		}
		// Every hop was trusted: the leftmost entry is the origin client.
		if a, err := netip.ParseAddr(strings.TrimSpace(parts[0])); err == nil {
			return a
		}
	}
	if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
		return a
	}
	return peer
}

func parseAddr(remoteAddr string) netip.Addr {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	a, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

type ctxKey struct{}

// Middleware resolves the client IP once and stashes it in the request context
// for clientIP() readers downstream (rate limiter, handlers).
func (t Trusted) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr := t.Resolve(r)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, addr)))
	})
}

// FromContext returns the resolved client IP string (host only) and whether the
// middleware set it. Callers fall back to their own parsing when ok is false.
func FromContext(ctx context.Context) (string, bool) {
	a, ok := ctx.Value(ctxKey{}).(netip.Addr)
	if !ok || !a.IsValid() {
		return "", false
	}
	return a.String(), true
}

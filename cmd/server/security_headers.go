package main

import (
	"net/http"
	"strings"
)

// securityHeaders wraps the mux with baseline hardening headers applied to
// every response. These are cheap, broadly-compatible defenses; the reverse
// proxy (Caddy) may set additional ones in front.
//
// Content-Security-Policy is shipped by the app itself, not left to the proxy
// (v0.8.2): the SPA carries its own tailored, hash-based policy in the built
// HTML (web/vite.config.ts), and backend responses below — JSON, binary and
// redirects, which load no subresources — get a maximally strict policy here.
// This is defence in depth on our own origin and does not depend on every
// operator configuring Caddy correctly.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Don't let browsers MIME-sniff responses into a different type.
		h.Set("X-Content-Type-Options", "nosniff")
		// Disallow framing (clickjacking).
		h.Set("X-Frame-Options", "DENY")
		// Don't leak full URLs (which may carry ids) to third parties.
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// Enforce HTTPS once the connection is already secure. Harmless over
		// plaintext dev (the header is ignored by browsers on http://).
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		// Backend (non-SPA) responses load nothing: lock them all the way down.
		// SvelteKit routes (the SPA, incl. /oauth/consent) are served elsewhere
		// and carry their own CSP meta, so these prefixes must stay backend-only.
		if isBackendPath(r.URL.Path) {
			h.Set("Content-Security-Policy", backendCSP)
		}
		next.ServeHTTP(w, r)
	})
}

// backendCSP is the policy for backend responses (JSON/binary/redirect).
const backendCSP = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// backendPrefixes are paths served by the Go API, never by the SvelteKit SPA.
var backendPrefixes = []string{
	"/api/", "/webhooks/", "/cairn.v1.", "/cairn.worker.v1.",
	"/.well-known/", "/metrics", "/healthz", "/readyz",
}

func isBackendPath(p string) bool {
	for _, pre := range backendPrefixes {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

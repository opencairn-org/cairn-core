package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("baseline on every response", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "strict-origin-when-cross-origin",
		} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
	})

	t.Run("backend paths get the strict CSP", func(t *testing.T) {
		for _, p := range []string{"/api/activities", "/webhooks/x", "/healthz", "/.well-known/oauth-authorization-server"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if got := rec.Header().Get("Content-Security-Policy"); got != backendCSP {
				t.Errorf("CSP for %s = %q, want %q", p, got, backendCSP)
			}
		}
	})

	t.Run("SPA paths carry no CSP header (the built HTML's meta governs)", func(t *testing.T) {
		for _, p := range []string{"/", "/oauth/consent", "/activities", "/login"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if got := rec.Header().Get("Content-Security-Policy"); got != "" {
				t.Errorf("CSP for SPA path %s = %q, want none", p, got)
			}
		}
	})
}

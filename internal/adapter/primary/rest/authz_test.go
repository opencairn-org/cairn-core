package rest

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var routeRe = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) (/[^"]*)"`)

// registeredRoutes scans the package source for every mux.HandleFunc pattern.
func registeredRoutes(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]string{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range routeRe.FindAllStringSubmatch(string(b), -1) {
			routes[m[1]+" "+m[2]] = m[2]
		}
	}
	return routes
}

// Every /api route must match an explicit policy rule — never the fail-closed
// fallback. A new route without a family fails here until it is classified.
func TestEveryAPIRouteIsClassified(t *testing.T) {
	routes := registeredRoutes(t)
	if len(routes) < 150 {
		t.Fatalf("found only %d routes; the scanner regex likely broke", len(routes))
	}
	for r, path := range routes {
		if !strings.HasPrefix(path, "/api/") {
			continue
		}
		pol := classify(path)
		if !pol.classified || !pol.explicit {
			t.Errorf("%s has no explicit scope policy (classified=%v explicit=%v); add it to authz.go",
				r, pol.classified, pol.explicit)
		}
	}
}

func TestSensitiveRoutesAreSessionOnly(t *testing.T) {
	for _, p := range []string{
		"/api/pats", "/api/pats/{id}", "/api/sessions", "/api/sessions/{id}",
		"/api/identities/{id}", "/api/oauth/apps", "/api/passkeys/{id}",
		"/api/admin/users", "/api/admin/nats/rotate-account-key", "/auth/password/change",
	} {
		if got := classify(p); got.level != accSession {
			t.Errorf("classify(%q).level = %d, want accSession(%d)", p, got.level, accSession)
		}
	}
}

func TestScopedFamilies(t *testing.T) {
	cases := map[string]string{
		"/api/activities":                "activities",
		"/api/activities/{id}/projected": "activities",
		"/api/activities/{id}/kudos":     "social",
		"/api/activities/{id}/comments":  "social",
		"/api/segments":                  "segments",
		"/api/metrics":                   "training",
		"/api/athlete/metrics":           "training",
		"/api/connections":               "connections",
		"/api/accounts":                  "connections",
		"/api/notifications/webhooks":    "notifications",
		"/api/profile/privacy-zones":     "profile",
		"/api/feed/home":                 "social",
		"/api/users/{id}/follow":         "social",
	}
	for p, fam := range cases {
		got := classify(p)
		if got.level != accScoped || got.family != fam {
			t.Errorf("classify(%q) = {level %d, family %q}, want scoped %q", p, got.level, got.family, fam)
		}
	}
}

func TestPublicAndSPA(t *testing.T) {
	for _, p := range []string{
		"/oauth/token", "/auth/webauthn/login/start",
		"/.well-known/oauth-authorization-server", "/webhooks/x",
		"/api/shared/tok", "/api/profiles/bob", "/content/tok",
	} {
		if got := classify(p); got.level != accPublic {
			t.Errorf("classify(%q).level = %d, want accPublic(%d)", p, got.level, accPublic)
		}
	}
	for _, p := range []string{"/", "/activities", "/login"} {
		if got := classify(p); got.classified {
			t.Errorf("classify(%q) classified=true; a SPA path should pass through", p)
		}
	}
}

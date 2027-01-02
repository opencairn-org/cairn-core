package rest

import (
	"net/http"
	"strings"

	"github.com/opencairn-org/cairn-core/internal/domain"
	authuc "github.com/opencairn-org/cairn-core/internal/usecase/auth"
)

// Route authorization for the REST surface.
//
// Cookie sessions carry the user's full authority. OAuth access tokens AND
// personal access tokens are scoped: a token may reach a data route only with
// that route's scope family, and may never reach a sensitive route (account,
// token, session, identity, passkey, admin), which are cookie-session-only —
// the same model Connect enforces via its ScopeInterceptor. This reverses the
// v0.8.1 "any :write scope unlocks every mutation, PATs unrestricted" rule
// (docs/api-scopes.md); it is enforced centrally here so a handler cannot
// forget it, and authzCoverageRoutes keeps every route classified.
type accessLevel int

const (
	// accPublic: no credential required; the handler applies any finer rule
	// (public share/profile views, login, OAuth/OIDC/webhook endpoints).
	accPublic accessLevel = iota
	// accAny: any authenticated caller, no scope (e.g. the user's quota).
	accAny
	// accSession: a cookie/session-token caller only; PAT and OAuth refused.
	accSession
	// accScoped: a session has full access; a PAT/OAuth token needs the
	// family scope for the request's method (write for mutations).
	accScoped
)

type routePolicy struct {
	level      accessLevel
	family     string // for accScoped
	classified bool   // false => not an API route we govern (pass through)
	explicit   bool   // matched an explicit rule (not the fail-closed fallback)
}

func mutatingMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// prefixRule maps a path prefix to a policy; the longest matching prefix wins.
type prefixRule struct {
	prefix string
	pol    routePolicy
}

func scoped(family string) routePolicy {
	return routePolicy{level: accScoped, family: family, classified: true, explicit: true}
}

// sessionPrefixes are the sensitive routes: cookie session only.
var sessionPrefixes = []string{
	"/api/admin/",
	"/api/sessions",
	"/api/identities",
	"/api/oauth/apps",
	"/api/pats",
	"/api/passkeys",
}

// publicPrefixes are served without a Cairn credential (the handler applies any
// finer rule: a share/profile token, a login, a provider callback, a webhook).
var publicPrefixes = []string{
	"/auth/",
	"/oauth/",
	"/.well-known/",
	"/webhooks/",
	"/content/",
	"/api/shared/",   // public share viewer (token in the handler)
	"/api/profiles/", // public profile view (visibility in the handler)
	"/api/instance/", // instance feature flags
	"/api/version",   // build info (version/commit/build_time); served by cmd/server
}

// familyPrefixes assign a scope family to data routes, longest prefix first.
var familyPrefixes = []prefixRule{
	{"/api/athlete", scoped("training")},
	{"/api/metrics", scoped("training")},
	{"/api/best-efforts", scoped("training")},
	{"/api/health", scoped("training")},
	{"/api/segments", scoped("segments")},
	{"/api/clubs", scoped("social")},
	{"/api/feed", scoped("social")},
	{"/api/blocks", scoped("social")},
	{"/api/comments/", scoped("social")},
	{"/api/reports", scoped("social")},
	{"/api/federation/", scoped("social")},
	{"/api/users/", scoped("social")},
	{"/api/notifications", scoped("notifications")},
	{"/api/connections", scoped("connections")},
	{"/api/webhook-endpoints", scoped("connections")},
	{"/api/accounts", scoped("connections")},
	{"/api/profile", scoped("profile")},
	{"/api/source-previews", scoped("activities")},
	{"/api/records", scoped("activities")},
	{"/api/best-efforts/", scoped("training")},
	{"/api/review-queue", scoped("activities")},
	{"/api/analysis", scoped("activities")},
	{"/api/overview", scoped("activities")},
	{"/api/stats", scoped("activities")},
	{"/api/settings/merge-policy", scoped("activities")},
	{"/api/shares/", scoped("activities")},
	{"/api/activities", scoped("activities")}, // social override below for kudos/comments
}

// matchSessionPrefix matches a session-only prefix (exact or sub-path).
func matchSessionPrefix(path string) (routePolicy, bool) {
	for _, p := range sessionPrefixes {
		base := strings.TrimSuffix(p, "/")
		if path == base || strings.HasPrefix(path, base+"/") {
			return routePolicy{level: accSession, classified: true, explicit: true}, true
		}
	}
	return routePolicy{}, false
}

// matchesPublicPrefix reports whether path is served without a credential.
func matchesPublicPrefix(path string) bool {
	for _, p := range publicPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// matchFamilyPrefix returns the scope policy of the longest matching data prefix.
func matchFamilyPrefix(path string) (routePolicy, bool) {
	best := routePolicy{}
	bestLen := -1
	for _, r := range familyPrefixes {
		if strings.HasPrefix(path, r.prefix) && len(r.prefix) > bestLen {
			best, bestLen = r.pol, len(r.prefix)
		}
	}
	return best, bestLen >= 0
}

// classify returns the policy for a method+path. classified=false means the
// path is not one we govern here (the SPA) — pass it through.
func classify(path string) routePolicy {
	if pol, ok := matchSessionPrefix(path); ok {
		return pol
	}
	// /auth/password/change is the one /auth route that needs a live session.
	if path == "/auth/password/change" {
		return routePolicy{level: accSession, classified: true, explicit: true}
	}
	if matchesPublicPrefix(path) {
		return routePolicy{level: accPublic, classified: true, explicit: true}
	}
	if path == "/api/quota" {
		return routePolicy{level: accAny, classified: true, explicit: true}
	}
	// Social actions nested under an activity (kudos, comments) are social,
	// not activities — check before the /api/activities family prefix.
	if strings.HasPrefix(path, "/api/activities") && (strings.Contains(path, "/kudos") || strings.Contains(path, "/comments")) {
		return scoped("social")
	}
	if pol, ok := matchFamilyPrefix(path); ok {
		return pol
	}
	// Any other /api route is governed and fails closed to session-only so a
	// new route is never silently reachable by a token; authzCoverageRoutes'
	// test flags it so it gets an explicit family instead.
	if strings.HasPrefix(path, "/api/") {
		return routePolicy{level: accSession, classified: true} // explicit:false (fail closed)
	}
	return routePolicy{} // not an API route (SPA): pass through
}

// GuardScopes enforces the route policy for every request before the mux
// dispatches. A session is always allowed through (its own handler authorizes);
// a token is held to the route's policy.
func (a *Auth) GuardScopes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pol := classify(r.URL.Path)
		if !pol.classified || pol.level == accPublic {
			next.ServeHTTP(w, r)
			return
		}
		cred := credentialOf(r)
		cred.TouchSession = false // the handler touches; don't double-count
		caller, ok := a.Callers.Authenticate(r.Context(), cred)
		if !ok {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		switch pol.level {
		case accSession:
			if caller.Kind != authuc.CallerSession {
				http.Error(w, "this endpoint requires a browser session", http.StatusForbidden)
				return
			}
		case accScoped:
			if caller.Kind != authuc.CallerSession &&
				!domain.ScopesGrant(caller.Scopes, pol.family, mutatingMethod(r.Method)) {
				http.Error(w, "insufficient scope for "+pol.family, http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

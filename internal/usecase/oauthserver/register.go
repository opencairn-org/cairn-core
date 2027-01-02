package oauthserver

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"

	"github.com/opencairn-org/cairn-core/internal/domain"
)

// Registration is an RFC 7591 client registration request.
type Registration struct {
	ClientName              string
	RedirectURIs            []string
	GrantTypes              []string
	Scope                   string
	TokenEndpointAuthMethod string
	// SoftwareID / SoftwareVersion (RFC 7591 §2) name the application.
	SoftwareID      string
	SoftwareVersion string
}

// Registered is the stored client and, for a confidential client, its
// one-time plaintext secret.
type Registered struct {
	Client domain.OAuthClient
	Secret string
}

// registrationFieldMax caps free-text registration metadata.
const registrationFieldMax = 200

// maxRedirectURIs caps how many redirect targets one client may register.
const maxRedirectURIs = 10

// redirectURIMax bounds a single redirect_uri so the registration table cannot
// be stuffed with huge values.
const redirectURIMax = 2048

// validateRedirectURI enforces the only redirect schemes an OAuth client may use
// (RFC 8252): https anywhere, http on a loopback host, or a reverse-domain
// private-use scheme for a native app (e.g. com.example.app:/cb). Everything
// else — above all javascript:, data:, vbscript:, file: — is refused, so a
// dangerous redirect can never reach the stored client or the consent page.
func validateRedirectURI(raw string) error {
	if raw == "" || len(raw) > redirectURIMax {
		return protoErr("invalid_redirect_uri", "redirect_uri is missing or too long")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return protoErr("invalid_redirect_uri", "redirect_uri is not a valid URL")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return protoErr("invalid_redirect_uri", "redirect_uri must not contain a fragment")
	}
	switch scheme := strings.ToLower(u.Scheme); {
	case scheme == "https":
		if u.Host == "" {
			return protoErr("invalid_redirect_uri", "https redirect_uri needs a host")
		}
	case scheme == "http":
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" && h != "::1" {
			return protoErr("invalid_redirect_uri", "http redirect_uri is only allowed on loopback")
		}
	case isPrivateUseScheme(scheme):
		// A native-app custom scheme; any path/opaque form is fine.
	default:
		return protoErr("invalid_redirect_uri",
			"redirect_uri scheme must be https, http on loopback, or a reverse-domain app scheme")
	}
	return nil
}

// isPrivateUseScheme reports whether scheme is a reverse-domain private-use URI
// scheme (RFC 8252 §7.1): it must contain a dot and only scheme-legal bytes.
// The dot requirement alone rejects javascript, data, vbscript and file.
func isPrivateUseScheme(scheme string) bool {
	if !strings.Contains(scheme, ".") {
		return false
	}
	for i, c := range scheme {
		switch {
		case c >= 'a' && c <= 'z':
		case i > 0 && (c >= '0' && c <= '9' || c == '.' || c == '-' || c == '+'):
		default:
			return false
		}
	}
	return scheme[0] != '.'
}

// clipField trims s and caps it at registrationFieldMax runes.
func clipField(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > registrationFieldMax {
		return string(r[:registrationFieldMax])
	}
	return s
}

// Register stores a dynamically registered client; unset fields default to a
// public, read-only PKCE client.
func (s *Server) Register(ctx context.Context, req Registration) (Registered, error) {
	if len(req.RedirectURIs) == 0 {
		return Registered{}, protoErr("invalid_redirect_uri", "at least one redirect_uri is required")
	}
	if len(req.RedirectURIs) > maxRedirectURIs {
		return Registered{}, protoErr("invalid_redirect_uri", "too many redirect_uris")
	}
	for _, u := range req.RedirectURIs {
		if err := validateRedirectURI(u); err != nil {
			return Registered{}, err
		}
	}
	authMethod := req.TokenEndpointAuthMethod
	if authMethod == "" {
		authMethod = "none"
	}
	grants := req.GrantTypes
	if len(grants) == 0 {
		grants = []string{"authorization_code", "refresh_token", domain.GrantTypeDeviceCode}
	}
	scopes := domain.ReadOnlyScopes
	if req.Scope != "" {
		scopes = domain.FilterRequestedScopes(domain.ParseScopes(req.Scope), domain.SupportedScopes)
	}
	name := clipField(req.ClientName)
	if name == "" {
		name = "Dynamic client"
	}
	out := Registered{Client: domain.OAuthClient{
		ClientID:                "cairn_dcr_" + randString(16),
		Name:                    name,
		RedirectURIs:            req.RedirectURIs,
		GrantTypes:              grants,
		Scopes:                  scopes,
		TokenEndpointAuthMethod: authMethod,
		IsDynamic:               true,
		SoftwareID:              clipField(req.SoftwareID),
		SoftwareVersion:         clipField(req.SoftwareVersion),
	}}
	if authMethod != "none" {
		out.Secret = randString(40)
		h := sha256.Sum256([]byte(out.Secret))
		out.Client.SecretHash = h[:]
	}
	if err := s.Repo.CreateClient(ctx, out.Client); err != nil {
		return Registered{}, serverErr("could not register client", fmt.Errorf("register client: %w", err))
	}
	return out, nil
}

package oauthserver

import "testing"

func TestValidateRedirectURI(t *testing.T) {
	t.Parallel()
	ok := []string{
		"https://app.example.com/cb",
		"https://app.example.com:8443/cb?x=1",
		"http://localhost:1234/cb",
		"http://127.0.0.1/cb",
		"http://[::1]:9000/cb",
		"com.example.app:/oauth2redirect",
		"org.opencairn.cairn:/cb",
	}
	for _, u := range ok {
		if err := validateRedirectURI(u); err != nil {
			t.Errorf("validateRedirectURI(%q) = %v, want nil", u, err)
		}
	}
	bad := []string{
		"javascript:alert(document.cookie)",
		"javascript:fetch('/api/pats',{method:'POST'})",
		"data:text/html,<script>1</script>",
		"vbscript:msgbox",
		"file:///etc/passwd",
		"http://evil.example.com/cb", // http only on loopback
		"HTTP://evil.example.com/cb", // scheme case must not bypass
		"https:///nohost",            // https needs a host
		"appscheme:/cb",              // no dot -> not a reverse-domain scheme
		"https://app.example.com/cb#frag",
		"",
		"://nonsense",
	}
	for _, u := range bad {
		if err := validateRedirectURI(u); err == nil {
			t.Errorf("validateRedirectURI(%q) = nil, want error", u)
		}
	}
}

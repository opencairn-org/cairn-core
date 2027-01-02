package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestResolve(t *testing.T) {
	trusted := NewTrusted([]string{"10.0.0.0/8", "192.168.1.1"})
	cases := []struct {
		name, remote, xff, realip, want string
	}{
		{"untrusted peer ignores xff", "203.0.113.9:1234", "1.2.3.4", "", "203.0.113.9"},
		{"trusted peer takes real client", "10.0.0.5:4321", "203.0.113.7, 10.0.0.5", "", "203.0.113.7"},
		{"trusted chain walks to first untrusted", "10.0.0.5:1", "203.0.113.7, 10.0.0.9, 10.0.0.5", "", "203.0.113.7"},
		{"bare trusted ip", "192.168.1.1:80", "198.51.100.2", "", "198.51.100.2"},
		{"trusted peer no xff uses real-ip", "10.0.0.5:1", "", "198.51.100.3", "198.51.100.3"},
		{"no trusted set", "10.0.0.5:1", "1.2.3.4", "", "10.0.0.5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := trusted
			if c.name == "no trusted set" {
				tr = NewTrusted(nil)
			}
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.remote
			if c.xff != "" {
				r.Header.Set("X-Forwarded-For", c.xff)
			}
			if c.realip != "" {
				r.Header.Set("X-Real-IP", c.realip)
			}
			if got := tr.Resolve(r).String(); got != c.want {
				t.Fatalf("Resolve = %q, want %q", got, c.want)
			}
		})
	}
}

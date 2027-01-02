package domain

import (
	"testing"
	"time"
)

func TestSessionIsActiveWithinIdle(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	s := Session{ExpiresAt: now.Add(24 * time.Hour), LastSeenAt: now.Add(-2 * time.Hour)}
	if !s.IsActiveWithin(now, 0) {
		t.Fatal("idleMax=0 must disable the idle check")
	}
	if !s.IsActiveWithin(now, 3*time.Hour) {
		t.Fatal("seen 2h ago must be active within a 3h idle window")
	}
	if s.IsActiveWithin(now, time.Hour) {
		t.Fatal("seen 2h ago must be idle-expired within a 1h idle window")
	}
	// Never touched: CreatedAt stands in.
	s2 := Session{ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now.Add(-5 * time.Hour)}
	if s2.IsActiveWithin(now, time.Hour) {
		t.Fatal("untouched session older than idle window must be expired")
	}
	// A revoked or absolutely-expired session is never active.
	revoked := now
	s3 := Session{ExpiresAt: now.Add(time.Hour), LastSeenAt: now, RevokedAt: &revoked}
	if s3.IsActiveWithin(now, time.Hour) {
		t.Fatal("revoked session must not be active")
	}
}

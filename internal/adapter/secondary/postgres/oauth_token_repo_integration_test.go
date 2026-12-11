//go:build integration

package postgres

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opencairn-org/cairn-core/internal/auth"
	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/port"
)

type reauthFixture struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	accts  *ExternalAccountRepo
	tokens *OAuthTokenRepo
	queue  *ImportQueueRepo
	link   domain.ExternalAccount
	id     domain.ExternalAccountID
	exp    time.Time
}

// newReauthFixture links an account with a token stored outside the grace
// window and one queued import.
func newReauthFixture(t *testing.T) reauthFixture {
	t.Helper()
	ctx, pool := requirePool(t)
	sb, err := auth.NewSecretBoxFromMasterKey("dGVzdC1tYXN0ZXIta2V5LTMyLWJ5dGVzLWxvbmctISE=")
	if err != nil {
		t.Fatal(err)
	}
	uid := seedUser(t)
	f := reauthFixture{
		ctx: ctx, pool: pool, accts: NewExternalAccountRepo(pool, 0, 0), tokens: NewOAuthTokenRepo(pool, sb),
		queue: NewImportQueueRepo(pool), exp: time.Now().Add(time.Hour).UTC().Truncate(time.Second),
		link: domain.ExternalAccount{UserID: uid, Provider: "reauth-" + uid.String()[:8], ProviderAccountID: "pa"},
	}
	if f.id, err = f.accts.CreateAccount(ctx, f.link); err != nil {
		t.Fatal(err)
	}
	if err := f.tokens.StoreToken(ctx, f.id, port.StoreTokenInput{State: port.TokenState{AccessToken: "at", RefreshToken: "rt", ExpiresAt: f.exp}}); err != nil {
		t.Fatalf("StoreToken: %v", err)
	}
	f.age(t)
	if _, err := f.queue.Enqueue(ctx, []domain.ImportQueueItem{{
		ExternalAccountID: f.id, UserID: uid, Provider: f.link.Provider, ItemType: domain.ImportItemActivity, ExternalID: "1",
	}}); err != nil {
		t.Fatal(err)
	}
	return f
}

// age moves the last token write out of the grace window.
func (f reauthFixture) age(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, `UPDATE external_accounts SET token_stored_at = now() - interval '10 minutes' WHERE id = $1`, f.id.UUID()); err != nil {
		t.Fatal(err)
	}
}

func (f reauthFixture) mark(t *testing.T, in port.NeedsReauthInput) bool {
	t.Helper()
	flagged, err := f.tokens.MarkNeedsReauth(f.ctx, f.id, in)
	if err != nil {
		t.Fatalf("MarkNeedsReauth: %v", err)
	}
	return flagged
}

func (f reauthFixture) status(t *testing.T) (domain.ExternalAccountStatus, string) {
	t.Helper()
	a, err := f.accts.GetExternalAccount(f.ctx, f.id)
	if err != nil {
		t.Fatal(err)
	}
	return a.Status, a.StatusReason
}

func (f reauthFixture) pending(t *testing.T) bool {
	t.Helper()
	ids, err := f.queue.AccountsWithPending(f.ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Contains(ids, f.id)
}

// TestOAuthTokenRepo_MarkNeedsReauth flags an account through the real CHECK
// constraint, hides its token and backlog from workers and clears on a
// re-link or a status reset.
func TestOAuthTokenRepo_MarkNeedsReauth(t *testing.T) {
	f := newReauthFixture(t)
	if !f.pending(t) {
		t.Fatal("active account's backlog not listed")
	}

	if !f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant"}) {
		t.Fatal("report did not flag")
	}
	if st, reason := f.status(t); st != domain.ExternalAccountStatusAuthInvalid || reason != "invalid_grant" {
		t.Fatalf("flagged account = %q/%q", st, reason)
	}
	if _, err := f.tokens.GetToken(f.ctx, f.id); !errors.Is(err, port.ErrTokenNeedsReauth) {
		t.Fatalf("GetToken on a flagged account = %v, want ErrTokenNeedsReauth", err)
	}
	if f.mark(t, port.NeedsReauthInput{Reason: "again"}) {
		t.Fatal("second report reported a transition")
	}
	if _, reason := f.status(t); reason != "invalid_grant" {
		t.Fatalf("second report overwrote the reason: %q", reason)
	}
	due, err := f.accts.ListAccountsDueForReconcile(f.ctx, time.Now(), 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range due {
		if a.ID == f.id {
			t.Fatal("flagged account is due for reconcile")
		}
	}
	if f.pending(t) {
		t.Fatal("flagged account's backlog still dispatched")
	}

	// A credential edit reactivates through UpdateStatus.
	var before time.Time
	_ = f.pool.QueryRow(f.ctx, `SELECT updated_at FROM external_accounts WHERE id = $1`, f.id.UUID()).Scan(&before)
	if err := f.accts.UpdateStatus(f.ctx, f.id, domain.ExternalAccountStatusActive, ""); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	var reasonNull bool
	var after time.Time
	if err := f.pool.QueryRow(f.ctx, `SELECT status_reason IS NULL, updated_at FROM external_accounts WHERE id = $1`, f.id.UUID()).Scan(&reasonNull, &after); err != nil || !reasonNull || !after.After(before) {
		t.Fatalf("UpdateStatus: reason NULL %v, updated_at %v -> %v (%v)", reasonNull, before, after, err)
	}
	if _, err := f.tokens.GetToken(f.ctx, f.id); err != nil || !f.pending(t) {
		t.Fatalf("after UpdateStatus: token %v, backlog listed %v", err, f.pending(t))
	}

	// Re-linking the same provider account reactivates it.
	if !f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant"}) {
		t.Fatal("re-flag")
	}
	if again, err := f.accts.CreateAccount(f.ctx, f.link); err != nil || again != f.id {
		t.Fatalf("re-link: %v %s", err, again)
	}
	if st, reason := f.status(t); st != domain.ExternalAccountStatusActive || reason != "" {
		t.Fatalf("re-linked account = %q/%q", st, reason)
	}
	if _, err := f.tokens.GetToken(f.ctx, f.id); err != nil || !f.pending(t) {
		t.Fatalf("after re-link: token %v, backlog listed %v", err, f.pending(t))
	}

	if _, err := f.tokens.MarkNeedsReauth(f.ctx, domain.ExternalAccountID(f.link.UserID), port.NeedsReauthInput{}); !errors.Is(err, port.ErrTokenAccountNotFound) {
		t.Fatalf("unknown account = %v", err)
	}
}

// A report from a refresh that raced a newer token must not flag a healthy
// account.
func TestOAuthTokenRepo_MarkNeedsReauthStale(t *testing.T) {
	t.Run("token written within the grace window", func(t *testing.T) {
		f := newReauthFixture(t)
		// A reconnect stored a new grant while an old refresh was in flight.
		if err := f.tokens.ReplaceToken(f.ctx, f.id, port.TokenState{AccessToken: "at2", RefreshToken: "rt2", ExpiresAt: f.exp}); err != nil {
			t.Fatal(err)
		}
		if f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant"}) {
			t.Fatal("flagged right after a reconnect")
		}
		// Likewise right after another worker's refresh won.
		f.age(t)
		next := port.StoreTokenInput{State: port.TokenState{AccessToken: "at3", ExpiresAt: f.exp.Add(time.Hour)}, PreviousExpiresAt: f.exp}
		if err := f.tokens.StoreToken(f.ctx, f.id, next); err != nil {
			t.Fatal(err)
		}
		if f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant"}) {
			t.Fatal("flagged right after a refresh")
		}
		if st, _ := f.status(t); st != domain.ExternalAccountStatusActive {
			t.Fatalf("status %q", st)
		}
	})

	t.Run("refresh started from an older token", func(t *testing.T) {
		f := newReauthFixture(t)
		if f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant", PreviousExpiresAt: f.exp.Add(-time.Hour)}) {
			t.Fatal("flagged over a newer token")
		}
		if st, _ := f.status(t); st != domain.ExternalAccountStatusActive {
			t.Fatalf("status %q", st)
		}
		if !f.mark(t, port.NeedsReauthInput{Reason: "invalid_grant", PreviousExpiresAt: f.exp}) {
			t.Fatal("report on the current token did not flag")
		}
	})
}

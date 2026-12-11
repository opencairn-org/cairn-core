//go:build integration

package providerlink

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/opencairn-org/cairn-core/internal/adapter/secondary/postgres"
	"github.com/opencairn-org/cairn-core/internal/auth"
	"github.com/opencairn-org/cairn-core/internal/db"
	"github.com/opencairn-org/cairn-core/internal/db/dbtest"
	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/port"
)

// tokenExchanger hands out whatever token the test sets next.
type tokenExchanger struct {
	tok      port.TokenState
	acctID   string
	exchange int
}

func (e *tokenExchanger) ExchangeCode(context.Context, string, string, domain.UserProviderConfig, port.CodeExchange) (port.TokenState, string, error) {
	e.exchange++
	return e.tok, e.acctID, nil
}

type pgConnFixture struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	conns  *Connections
	tokens *postgres.OAuthTokenRepo
	accts  *postgres.ExternalAccountRepo
	ex     *tokenExchanger
	user   domain.UserID
	conn   domain.ConnectionID
	strava domain.ProviderMeta
}

func newPGConnFixture(t *testing.T) pgConnFixture {
	t.Helper()
	url := os.Getenv("CAIRN_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("CAIRN_TEST_DATABASE_URL unset — skipping integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	pool, err := db.Open(ctx, db.Config{URL: url, MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := dbtest.MigrateUp(ctx, pool); err != nil {
		t.Fatal(err)
	}
	sb, err := auth.NewSecretBoxFromMasterKey("dGVzdC1tYXN0ZXIta2V5LTMyLWJ5dGVzLWxvbmctISE=")
	if err != nil {
		t.Fatal(err)
	}
	uid := domain.UserID(uuid.New())
	suffix := uid.String()[:8]
	if err := postgres.NewUserRepo(pool).CreateUser(ctx, domain.User{
		ID: uid, Username: "relink-" + suffix, Email: "relink-" + suffix + "@example.com", DisplayName: "Relink",
		Role: domain.UserRoleUser, Status: domain.UserStatusActive, Units: domain.UserUnitsMetric,
	}, domain.Credentials{UserID: uid}); err != nil {
		t.Fatal(err)
	}
	cfgs := postgres.NewUserProviderConfigRepo(pool, sb)
	connID, err := cfgs.Create(ctx, domain.UserProviderConfig{UserID: uid, Provider: "strava", ClientID: "app", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	f := pgConnFixture{
		ctx: ctx, pool: pool, user: uid, conn: connID,
		tokens: postgres.NewOAuthTokenRepo(pool, sb),
		accts:  postgres.NewExternalAccountRepo(pool, 0, 0),
		ex:     &tokenExchanger{acctID: "relink-" + suffix},
	}
	f.conns = &Connections{
		Providers: testRegistry(), Configs: cfgs, Accounts: f.accts, Tokens: f.tokens,
		Tx: postgres.NewTxManager(pool), Pools: fakePools{}, Exchanger: f.ex, Log: discard,
	}
	f.strava, _ = f.conns.OAuthProvider(ctx, "strava")
	return f
}

func (f pgConnFixture) link(t *testing.T, tok port.TokenState) (domain.ExternalAccountID, error) {
	t.Helper()
	f.ex.tok = tok
	return f.conns.Complete(f.ctx, f.user, f.strava, f.conn, port.CodeExchange{Code: "code"}, "")
}

// Reconnecting an already linked account replaces its token, whatever the
// stored expiry, and makes a flagged account active again.
func TestReconnectStoresNewToken(t *testing.T) {
	f := newPGConnFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	id, err := f.link(t, port.TokenState{AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: now.Add(6 * time.Hour)})
	if err != nil {
		t.Fatalf("first link: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx,
		`UPDATE external_accounts SET status = 'auth_invalid', status_reason = 'invalid_grant' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}

	again, err := f.link(t, port.TokenState{AccessToken: "at2", RefreshToken: "rt2", ExpiresAt: now.Add(5 * time.Hour)})
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if again != id {
		t.Fatalf("reconnect made a new account %s, want %s", again, id)
	}
	got, err := f.tokens.GetToken(f.ctx, id)
	if err != nil || got.AccessToken != "at2" || got.RefreshToken != "rt2" || !got.ExpiresAt.Equal(now.Add(5*time.Hour)) {
		t.Fatalf("stored token = %+v, %v", got, err)
	}
	acct, err := f.accts.GetExternalAccount(f.ctx, id)
	if err != nil || acct.Status != domain.ExternalAccountStatusActive || acct.StatusReason != "" {
		t.Fatalf("account = %q/%q, %v", acct.Status, acct.StatusReason, err)
	}

	// A grant without a refresh token keeps the stored one.
	if _, err := f.link(t, port.TokenState{AccessToken: "at3", ExpiresAt: now.Add(4 * time.Hour)}); err != nil {
		t.Fatalf("reconnect without refresh token: %v", err)
	}
	if got, err := f.tokens.GetToken(f.ctx, id); err != nil || got.AccessToken != "at3" || got.RefreshToken != "rt2" {
		t.Fatalf("stored token = %+v, %v", got, err)
	}
}

// failingReplace refuses the token write so the link must roll back.
type failingReplace struct{ port.OAuthTokenRepo }

func (failingReplace) ReplaceToken(context.Context, domain.ExternalAccountID, port.TokenState) error {
	return errors.New("token write failed")
}

// A reconnect whose token write fails leaves the account as it was: still
// flagged, still holding the old token.
func TestReconnectRollsBackWithoutToken(t *testing.T) {
	f := newPGConnFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	id, err := f.link(t, port.TokenState{AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: now.Add(6 * time.Hour)})
	if err != nil {
		t.Fatalf("first link: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx,
		`UPDATE external_accounts SET status = 'auth_invalid', status_reason = 'invalid_grant' WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	f.conns.Tokens = failingReplace{f.tokens}
	if _, err := f.link(t, port.TokenState{AccessToken: "at2", RefreshToken: "rt2", ExpiresAt: now.Add(5 * time.Hour)}); err == nil {
		t.Fatal("reconnect succeeded without a token")
	}
	acct, err := f.accts.GetExternalAccount(f.ctx, id)
	if err != nil || acct.Status != domain.ExternalAccountStatusAuthInvalid || acct.StatusReason != "invalid_grant" {
		t.Fatalf("account = %q/%q, %v", acct.Status, acct.StatusReason, err)
	}
	var enc []byte
	if err := f.pool.QueryRow(f.ctx, `SELECT access_token_encrypted FROM external_accounts WHERE id = $1`, id.UUID()).Scan(&enc); err != nil || len(enc) == 0 {
		t.Fatalf("old token gone: %v", err)
	}
}

// The refresh path keeps its compare-and-set; a fresh grant writes over any
// stored expiry.
func TestTokenStoreModes(t *testing.T) {
	f := newPGConnFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	id, err := f.link(t, port.TokenState{AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	stale := port.StoreTokenInput{State: port.TokenState{AccessToken: "late", ExpiresAt: now.Add(2 * time.Hour)}, PreviousExpiresAt: now}
	if err := f.tokens.StoreToken(f.ctx, id, stale); !errors.Is(err, port.ErrTokenStaleStore) {
		t.Fatalf("stale refresh = %v", err)
	}
	fresh := port.StoreTokenInput{State: port.TokenState{AccessToken: "at2", ExpiresAt: now.Add(2 * time.Hour)}, PreviousExpiresAt: now.Add(time.Hour)}
	if err := f.tokens.StoreToken(f.ctx, id, fresh); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if got, _ := f.tokens.GetToken(f.ctx, id); got.AccessToken != "at2" || got.RefreshToken != "rt1" {
		t.Fatalf("after refresh %+v", got)
	}
	if err := f.tokens.ReplaceToken(f.ctx, id, port.TokenState{AccessToken: "at3"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.tokens.GetToken(f.ctx, id); got.AccessToken != "at3" || got.RefreshToken != "rt1" || !got.ExpiresAt.IsZero() {
		t.Fatalf("after replace %+v", got)
	}
	if err := f.tokens.ReplaceToken(f.ctx, domain.ExternalAccountID(uuid.New()), port.TokenState{AccessToken: "x"}); !errors.Is(err, port.ErrTokenAccountNotFound) {
		t.Fatalf("unknown account = %v", err)
	}
}

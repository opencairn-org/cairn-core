package providerlink

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/domain/capability"
	"github.com/opencairn-org/cairn-core/internal/port"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

type published struct{ subject, msgID string }

type fakeBus struct {
	port.JobBus
	sent []published
	fail error
}

func (b *fakeBus) Publish(_ context.Context, subject, msgID string, _ []byte, _ ...port.PublishOpt) error {
	if b.fail != nil {
		return b.fail
	}
	b.sent = append(b.sent, published{subject, msgID})
	return nil
}

type fakeAccounts struct {
	port.ExternalAccountRepo
	byID       map[domain.ExternalAccountID]domain.ExternalAccount
	created    []domain.ExternalAccount
	failNew    error
	failRename error
	failList   error
}

func (f *fakeAccounts) HeldByOtherUser(_ context.Context, provider, providerAcct string, user domain.UserID) (bool, error) {
	for _, a := range f.byID {
		if a.Provider == provider && a.ProviderAccountID == providerAcct && a.UserID != user {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeAccounts) GetExternalAccount(_ context.Context, id domain.ExternalAccountID) (domain.ExternalAccount, error) {
	a, ok := f.byID[id]
	if !ok {
		return a, domain.ErrNotFound
	}
	return a, nil
}

// CreateAccount mirrors the repo's upsert: re-linking the same provider
// account on the same pool updates the row and makes it active again.
func (f *fakeAccounts) CreateAccount(_ context.Context, a domain.ExternalAccount) (domain.ExternalAccountID, error) {
	if f.failNew != nil {
		return domain.ExternalAccountID{}, f.failNew
	}
	if f.byID == nil {
		f.byID = map[domain.ExternalAccountID]domain.ExternalAccount{}
	}
	for id, o := range f.byID {
		if a.ProviderAccountID != "" && o.UserID == a.UserID && o.Provider == a.Provider &&
			o.ProviderAccountID == a.ProviderAccountID && o.AssignedWorkerName == a.AssignedWorkerName {
			o.ConnectionID, o.DisplayLabel, o.GrantedScopes = a.ConnectionID, a.DisplayLabel, a.GrantedScopes
			o.Status, o.StatusReason = domain.ExternalAccountStatusActive, ""
			f.byID[id] = o
			return id, nil
		}
	}
	a.ID = domain.ExternalAccountID(uuid.New())
	f.created = append(f.created, a)
	f.byID[a.ID] = a
	return a.ID, nil
}
func (f *fakeAccounts) ListAccountsForUser(_ context.Context, user domain.UserID) ([]domain.ExternalAccount, error) {
	if f.failList != nil {
		return nil, f.failList
	}
	var out []domain.ExternalAccount
	for _, a := range f.byID {
		if a.UserID == user {
			out = append(out, a)
		}
	}
	return out, nil
}
func (f *fakeAccounts) UpdateStatus(_ context.Context, id domain.ExternalAccountID, status domain.ExternalAccountStatus, reason string) error {
	a, ok := f.byID[id]
	if !ok {
		return domain.ErrNotFound
	}
	a.Status, a.StatusReason = status, reason
	f.byID[id] = a
	return nil
}

// RenameConnectionAccounts mirrors the unique index on (user, provider,
// provider_account_id, pool): a collision changes nothing.
func (f *fakeAccounts) RenameConnectionAccounts(_ context.Context, user domain.UserID, provider string, conn domain.ConnectionID, providerAcct, label string) error {
	if f.failRename != nil {
		return f.failRename
	}
	linked := func(a domain.ExternalAccount) bool {
		return a.ConnectionID != nil && *a.ConnectionID == conn && a.UserID == user && a.Provider == provider
	}
	for _, a := range f.byID {
		if !linked(a) {
			continue
		}
		for _, o := range f.byID {
			if !linked(o) && o.UserID == a.UserID && o.Provider == a.Provider &&
				o.ProviderAccountID == providerAcct && o.AssignedWorkerName == a.AssignedWorkerName {
				return domain.ErrUnique
			}
		}
	}
	for id, a := range f.byID {
		if linked(a) {
			a.ProviderAccountID, a.DisplayLabel = providerAcct, label
			f.byID[id] = a
		}
	}
	return nil
}
func (f *fakeAccounts) UpdateAccountConfig(_ context.Context, id domain.ExternalAccountID, patch map[string]any) error {
	a := f.byID[id]
	var cfg map[string]any
	if len(a.Config) > 0 {
		_ = json.Unmarshal(a.Config, &cfg)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	for k, v := range patch {
		cfg[k] = v
	}
	a.Config, _ = json.Marshal(cfg)
	f.byID[id] = a
	return nil
}

type fakeConfigs struct {
	port.UserProviderConfigRepo
	byID    map[domain.ConnectionID]domain.UserProviderConfig
	deleted []domain.ConnectionID
}

func (f *fakeConfigs) Create(_ context.Context, c domain.UserProviderConfig) (domain.ConnectionID, error) {
	c.ID = domain.ConnectionID(uuid.New())
	if f.byID == nil {
		f.byID = map[domain.ConnectionID]domain.UserProviderConfig{}
	}
	f.byID[c.ID] = c
	return c.ID, nil
}
func (f *fakeConfigs) GetByID(_ context.Context, id domain.ConnectionID) (domain.UserProviderConfig, error) {
	c, ok := f.byID[id]
	if !ok {
		return c, domain.ErrNotFound
	}
	return c, nil
}
func (f *fakeConfigs) Update(_ context.Context, c domain.UserProviderConfig) error {
	if _, ok := f.byID[c.ID]; !ok {
		return domain.ErrNotFound
	}
	f.byID[c.ID] = c
	return nil
}
func (f *fakeConfigs) Delete(_ context.Context, id domain.ConnectionID) error {
	f.deleted = append(f.deleted, id)
	delete(f.byID, id)
	return nil
}

type fakeTokens struct {
	port.OAuthTokenRepo
	stored      map[domain.ExternalAccountID]port.TokenState
	flagged     map[domain.ExternalAccountID]string
	failReplace error
	// lastReauth is the last report that flagged an account.
	lastReauth port.NeedsReauthInput
}

func (f *fakeTokens) GetToken(_ context.Context, id domain.ExternalAccountID) (port.TokenState, error) {
	st, ok := f.stored[id]
	if !ok {
		return st, port.ErrTokenAccountNotFound
	}
	return st, nil
}

// StoreToken mirrors the repo's compare-and-set: a stored expiry later than
// PreviousExpiresAt (zero: none stored yet) rejects the write as stale.
func (f *fakeTokens) StoreToken(_ context.Context, id domain.ExternalAccountID, in port.StoreTokenInput) error {
	if cur, ok := f.stored[id]; ok && !cur.ExpiresAt.IsZero() &&
		(in.PreviousExpiresAt.IsZero() || cur.ExpiresAt.After(in.PreviousExpiresAt)) {
		return port.ErrTokenStaleStore
	}
	if f.stored == nil {
		f.stored = map[domain.ExternalAccountID]port.TokenState{}
	}
	f.stored[id] = in.State
	return nil
}
func (f *fakeTokens) ReplaceToken(_ context.Context, id domain.ExternalAccountID, st port.TokenState) error {
	if f.failReplace != nil {
		return f.failReplace
	}
	if f.stored == nil {
		f.stored = map[domain.ExternalAccountID]port.TokenState{}
	}
	if st.RefreshToken == "" {
		st.RefreshToken = f.stored[id].RefreshToken
	}
	f.stored[id] = st
	return nil
}

// MarkNeedsReauth reports a transition only for an account not yet flagged.
func (f *fakeTokens) MarkNeedsReauth(_ context.Context, id domain.ExternalAccountID, in port.NeedsReauthInput) (bool, error) {
	if f.flagged == nil {
		f.flagged = map[domain.ExternalAccountID]string{}
	}
	if _, ok := f.flagged[id]; ok {
		return false, nil
	}
	f.flagged[id] = in.Reason
	f.lastReauth = in
	return true, nil
}

// fakePools is one pool per provider, "main", optionally declaring gear.
type fakePools struct{ gear, metrics, none bool }

func (p fakePools) KnownPoolNames(context.Context, string) []string {
	if p.none {
		return nil
	}
	return []string{"main"}
}
func (p fakePools) PoolDeclares(_ context.Context, _, pool string, dt capability.DataType) bool {
	if pool != "main" {
		return false
	}
	return (p.gear && dt == capability.DataTypeGear) || (p.metrics && dt == capability.DataTypeHRV)
}

type fixedRouter struct{ err error }

func (r fixedRouter) AccountWorker(context.Context, domain.ExternalAccount) (string, error) {
	return "main", r.err
}

// fakeExchanger records the last exchange it was asked for.
type fakeExchanger struct {
	err            error
	tok            *port.TokenState // nil: a bare "at"
	provider, pool string
	conn           domain.UserProviderConfig
	in             port.CodeExchange
}

func (e *fakeExchanger) ExchangeCode(_ context.Context, provider, pool string, conn domain.UserProviderConfig, in port.CodeExchange) (port.TokenState, string, error) {
	e.provider, e.pool, e.conn, e.in = provider, pool, conn, in
	if e.tok != nil {
		return *e.tok, "4242", e.err
	}
	return port.TokenState{AccessToken: "at"}, "4242", e.err
}

// testRegistry holds the two providers the seed migration ships.
func testRegistry() *fakeRegistry {
	return &fakeRegistry{byID: map[string]domain.ProviderMeta{
		"strava": {
			ID: "strava", DisplayName: "Strava", AuthMethod: domain.AuthMethodOAuth2,
			ActivityURLTemplate: "https://www.strava.com/activities/{id}",
			OAuth2: &domain.ProviderOAuth{
				AuthorizeURL: "https://www.strava.com/oauth/authorize", Scopes: []string{"read", "activity:read_all"},
				ScopeSeparator: ",", AuthorizeParams: map[string]string{"approval_prompt": "force"},
			},
		},
		"garmin": {ID: "garmin", DisplayName: "Garmin", AuthMethod: domain.AuthMethodCredentials},
	}}
}

type fakeRegistry struct {
	port.ProviderRegistry
	byID map[string]domain.ProviderMeta
}

func (r *fakeRegistry) Get(_ context.Context, id string) (domain.ProviderMeta, error) {
	m, ok := r.byID[id]
	if !ok {
		return m, domain.ErrNotFound
	}
	return m, nil
}

func newAccount(accts *fakeAccounts, owner domain.UserID) domain.ExternalAccount {
	a := domain.ExternalAccount{ID: domain.ExternalAccountID(uuid.New()), UserID: owner, Provider: "strava"}
	if accts.byID == nil {
		accts.byID = map[domain.ExternalAccountID]domain.ExternalAccount{}
	}
	accts.byID[a.ID] = a
	return a
}

func actionKind(err error) port.ActionErrorKind {
	var ae *port.ActionError
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return -1
}

func TestImportGearNeedsADeclaringPool(t *testing.T) {
	ctx := context.Background()
	accts := &fakeAccounts{}
	bus := &fakeBus{}
	owner := domain.UserID(uuid.New())
	acct := newAccount(accts, owner)
	j := &Jobs{Accounts: accts, Bus: bus, Router: fixedRouter{}, Pools: fakePools{}, Log: discard,
		Now: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }}

	if err := j.SyncGear(ctx, owner, acct.ID); !errors.Is(err, ErrGearNotSupported) {
		t.Fatalf("no gear pool: %v", err)
	}
	if err := j.ScheduledGearSync(ctx, acct); err != nil || len(bus.sent) != 0 {
		t.Fatalf("scheduled sync must skip silently: %v %v", err, bus.sent)
	}
	j.Pools = fakePools{gear: true}
	if err := j.SyncGear(ctx, owner, acct.ID); err != nil {
		t.Fatal(err)
	}
	want := published{"cairn.jobs.import_gear.strava.main", "import_gear:" + acct.ID.String() + ":2026-01-02T03:04"}
	if len(bus.sent) != 1 || bus.sent[0] != want {
		t.Fatalf("published %v", bus.sent)
	}
	if err := j.SyncGear(ctx, domain.UserID(uuid.New()), acct.ID); !errors.Is(err, errAccountGone) {
		t.Fatalf("foreign account: %v", err)
	}
	if err := (&Jobs{}).ImportGear(ctx, acct, "manual"); !errors.Is(err, errNoBus) {
		t.Fatalf("no bus: %v", err)
	}
}

func TestScheduledMetricsSync(t *testing.T) {
	ctx := context.Background()
	accts := &fakeAccounts{}
	bus := &fakeBus{}
	acct := newAccount(accts, domain.UserID(uuid.New()))
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	j := &Jobs{Accounts: accts, Bus: bus, Router: fixedRouter{}, Pools: fakePools{}, Log: discard, Now: func() time.Time { return now }}
	if err := j.ScheduledMetricsSync(ctx, acct); err != nil || len(bus.sent) != 0 {
		t.Fatalf("pool without metrics must skip silently: %v %v", err, bus.sent)
	}
	j.Pools = fakePools{metrics: true}
	if err := j.ScheduledMetricsSync(ctx, acct); err != nil || len(bus.sent) != 1 {
		t.Fatalf("first run: %v %v", err, bus.sent)
	}
	if last, ok := lastMetricsImport(accts.byID[acct.ID]); !ok || !last.Equal(now) {
		t.Fatalf("bookmark %v %v", last, ok)
	}
	// Within a day: nothing; a day later: the next window.
	now = now.Add(23 * time.Hour)
	if err := j.ScheduledMetricsSync(ctx, accts.byID[acct.ID]); err != nil || len(bus.sent) != 1 {
		t.Fatalf("too early: %v %v", err, bus.sent)
	}
	now = now.Add(2 * time.Hour)
	if err := j.ScheduledMetricsSync(ctx, accts.byID[acct.ID]); err != nil || len(bus.sent) != 2 {
		t.Fatalf("next day: %v %v", err, bus.sent)
	}
	if err := (&Jobs{}).ScheduledMetricsSync(ctx, acct); !errors.Is(err, errNoBus) {
		t.Fatalf("no bus: %v", err)
	}
}

func TestImportHealth(t *testing.T) {
	ctx := context.Background()
	accts := &fakeAccounts{}
	bus := &fakeBus{}
	owner := domain.UserID(uuid.New())
	acct := newAccount(accts, owner)
	j := &Jobs{Accounts: accts, Bus: bus, Router: fixedRouter{}, Pools: fakePools{}, Log: discard}
	if err := j.ImportHealth(ctx, owner, acct.ID, 7); !errors.Is(err, ErrMetricsNotSupported) || len(bus.sent) != 0 {
		t.Fatalf("pool without metrics: %v %v", err, bus.sent)
	}
	j.Pools = fakePools{metrics: true}
	if err := j.ImportHealth(ctx, owner, acct.ID, 7); err != nil || len(bus.sent) != 1 || bus.sent[0].subject != "cairn.jobs.import_metrics.strava.main" {
		t.Fatalf("import health: %v %v", err, bus.sent)
	}
	j.Router = fixedRouter{err: domain.ErrNoWorker}
	if k := actionKind(j.ImportHealth(ctx, owner, acct.ID, 7)); k != port.ActionErrorConflict {
		t.Fatalf("no pool: kind %v", k)
	}
	if k := actionKind((&Jobs{}).ImportHealth(ctx, owner, acct.ID, 7)); k != port.ActionErrorUnavailable {
		t.Fatalf("no bus: kind %v", k)
	}
	for in, want := range map[int]int{0: 30, -1: 30, 1: 1, 365: 365, 366: 30} {
		if got := HealthImportDays(in); got != want {
			t.Errorf("HealthImportDays(%d) = %d, want %d", in, got, want)
		}
	}
}

func newConnections() (*Connections, *fakeConfigs, *fakeAccounts, *fakeTokens) {
	cfgs, toks := &fakeConfigs{}, &fakeTokens{}
	accts := &fakeAccounts{}
	return &Connections{
		Providers: testRegistry(), Configs: cfgs, Accounts: accts, Tokens: toks,
		Pools: fakePools{}, Exchanger: &fakeExchanger{}, Log: discard,
	}, cfgs, accts, toks
}

func TestCreateConnection(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, _ := newConnections()
	user := domain.UserID(uuid.New())
	for _, in := range []NewConnection{
		{Provider: "nope", ClientID: "x"},
		{Provider: "strava", ClientID: " "},
		{Provider: "garmin", ClientID: "me@example.com"},
	} {
		if k := actionKind(func() error { _, err := c.Create(ctx, user, in); return err }()); k != port.ActionErrorInvalid {
			t.Errorf("%+v: kind %v", in, k)
		}
	}
	// OAuth provider: just the connection.
	if _, err := c.Create(ctx, user, NewConnection{Provider: "strava", ClientID: "123", ClientSecret: "s"}); err != nil || len(accts.created) != 0 {
		t.Fatalf("strava: %v %v", err, accts.created)
	}
	// Credential provider: the account comes with it.
	if _, err := c.Create(ctx, user, NewConnection{Provider: "garmin", ClientID: " me@example.com ", ClientSecret: "pw"}); err != nil {
		t.Fatal(err)
	}
	if len(accts.created) != 1 || accts.created[0].ProviderAccountID != "me@example.com" || accts.created[0].AssignedWorkerName != "main" {
		t.Fatalf("garmin account: %+v", accts.created)
	}
	// A failed link rolls the connection back.
	accts.failNew = errors.New("boom")
	if _, err := c.Create(ctx, user, NewConnection{Provider: "garmin", ClientID: "b@example.com", ClientSecret: "pw"}); err == nil || len(cfgs.deleted) != 1 {
		t.Fatalf("rollback: %v %v", err, cfgs.deleted)
	}
}

func TestConnectRoundTrip(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, toks := newConnections()
	user := domain.UserID(uuid.New())
	id, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: user, Provider: "strava", ClientID: "123"})
	strava, err := c.OAuthProvider(ctx, "strava")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.OAuthProvider(ctx, "garmin"); !errors.Is(err, ErrNotOAuth) {
		t.Fatalf("garmin: %v", err)
	}
	if _, err := c.OAuthProvider(ctx, "nope"); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown: %v", err)
	}

	target, verifier, err := c.AuthorizeURL(ctx, user, strava, id, "", "st", "https://cairn.test/cb")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(target)
	if u.Host != "www.strava.com" || u.Query().Get("state") != "st" || u.Query().Get("client_id") != "123" ||
		u.Query().Get("scope") != "read,activity:read_all" || u.Query().Get("approval_prompt") != "force" || verifier != "" {
		t.Fatalf("authorize url %q (verifier %q)", target, verifier)
	}
	if _, _, err := c.AuthorizeURL(ctx, domain.UserID(uuid.New()), strava, id, "", "st", ""); !errors.Is(err, ErrConfigureFirst) {
		t.Fatalf("foreign connection: %v", err)
	}
	if _, _, err := c.AuthorizeURL(ctx, user, strava, id, "bad name!", "st", ""); !errors.Is(err, ErrBadWorker) {
		t.Fatalf("bad worker: %v", err)
	}
	// PKCE providers get a verifier and an S256 challenge.
	pkce := strava
	pkce.OAuth2 = &domain.ProviderOAuth{AuthorizeURL: "https://auth.example/authorize?audience=x", PKCE: true, Scopes: []string{"a", "b"}}
	target, verifier, err = c.AuthorizeURL(ctx, user, pkce, id, "", "st", "https://cairn.test/cb")
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(target)
	if verifier == "" || u.Query().Get("code_challenge") == "" || u.Query().Get("code_challenge_method") != "S256" ||
		u.Query().Get("audience") != "x" || u.Query().Get("scope") != "a b" {
		t.Fatalf("pkce authorize url %q", target)
	}

	ex := &fakeExchanger{}
	c.Exchanger = ex
	acctID, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code", RedirectURI: "https://cairn.test/cb", CodeVerifier: "v"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if a := accts.byID[acctID]; a.ProviderAccountID != "4242" || a.DisplayLabel != "Strava" || len(a.GrantedScopes) != 2 || a.AssignedWorkerName != "main" {
		t.Fatalf("account %+v", a)
	}
	if toks.stored[acctID].AccessToken != "at" {
		t.Fatal("token not stored")
	}
	if ex.provider != "strava" || ex.pool != "main" || ex.in.CodeVerifier != "v" || ex.conn.ClientID != "123" {
		t.Fatalf("exchange went to %s/%s with %+v (conn %s)", ex.provider, ex.pool, ex.in, ex.conn.ClientID)
	}
	c.Exchanger = &fakeExchanger{err: errors.New("denied")}
	if _, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code"}, ""); !errors.Is(err, ErrExchangeFailed) {
		t.Fatalf("exchange failure: %v", err)
	}
	c.Exchanger = ex
	if _, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code"}, "bad name!"); !errors.Is(err, ErrBadWorker) {
		t.Fatalf("bad worker: %v", err)
	}
	// Nobody to exchange with.
	c.Pools = fakePools{none: true}
	if _, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code"}, ""); !errors.Is(err, ErrNoWorker) {
		t.Fatalf("no pool: %v", err)
	}
}

// A reconnect is a fresh grant: it replaces the stored token whatever its
// expiry and makes a flagged account active again.
func TestReconnectReplacesToken(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, toks := newConnections()
	tx := &fakeTx{}
	c.Tx = tx
	ex := &fakeExchanger{}
	c.Exchanger = ex
	strava, _ := c.OAuthProvider(ctx, "strava")
	user := domain.UserID(uuid.New())
	conn, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: user, Provider: "strava", ClientID: "app"})
	exp := time.Now().Add(6 * time.Hour)
	link := func(at, rt string, exp time.Time) (domain.ExternalAccountID, error) {
		ex.tok = &port.TokenState{AccessToken: at, RefreshToken: rt, ExpiresAt: exp}
		return c.Complete(ctx, user, strava, conn, port.CodeExchange{Code: "code"}, "")
	}
	id, err := link("at1", "rt1", exp)
	if err != nil {
		t.Fatal(err)
	}
	a := accts.byID[id]
	a.Status, a.StatusReason = domain.ExternalAccountStatusAuthInvalid, "invalid_grant"
	accts.byID[id] = a

	again, err := link("at2", "rt2", exp.Add(-time.Hour))
	if err != nil || again != id {
		t.Fatalf("reconnect: %v (account %s, want %s)", err, again, id)
	}
	if st := toks.stored[id]; st.AccessToken != "at2" || st.RefreshToken != "rt2" {
		t.Fatalf("stored token %+v", st)
	}
	if a := accts.byID[id]; a.Status != domain.ExternalAccountStatusActive || a.StatusReason != "" {
		t.Fatalf("account %q/%q", a.Status, a.StatusReason)
	}
	if tx.n != 2 {
		t.Fatalf("%d transactions, want one per link", tx.n)
	}

	toks.failReplace = errors.New("db down")
	if _, err := link("at3", "rt3", exp); actionKind(err) != port.ActionErrorInternal || !strings.Contains(err.Error(), "could not save token") {
		t.Fatalf("token write failure: %v", err)
	}
}

// A provider account belongs to one user: webhooks name only the athlete.
func TestConnectRefusesAccountOfAnotherUser(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, _ := newConnections()
	strava, _ := c.OAuthProvider(ctx, "strava")
	alice, bob := domain.UserID(uuid.New()), domain.UserID(uuid.New())
	aliceConn, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: alice, Provider: "strava", ClientID: "app1"})
	first, err := c.Complete(ctx, alice, strava, aliceConn, port.CodeExchange{Code: "code"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := c.Complete(ctx, alice, strava, aliceConn, port.CodeExchange{Code: "code"}, ""); err != nil || again == (domain.ExternalAccountID{}) {
		t.Fatalf("same-user relink: %v", err)
	}

	bobSameApp, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: bob, Provider: "strava", ClientID: "app1"})
	if _, err := c.Complete(ctx, bob, strava, bobSameApp, port.CodeExchange{Code: "code"}, ""); !errors.Is(err, ErrAlreadyLinked) {
		t.Fatalf("other user, same app: %v", err)
	}
	bobOwnApp, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: bob, Provider: "strava", ClientID: "app2"})
	if _, err := c.Complete(ctx, bob, strava, bobOwnApp, port.CodeExchange{Code: "code"}, ""); !errors.Is(err, ErrAlreadyLinked) {
		t.Fatalf("other user, own app: %v", err)
	}
	if _, ok := accts.byID[first]; !ok {
		t.Fatal("first account gone")
	}
}

// fakeTx counts the transactions the use case opens.
type fakeTx struct{ n int }

func (f *fakeTx) InTx(ctx context.Context, fn func(context.Context) error) error {
	f.n++
	return fn(ctx)
}

// Editing a credential connection's login renames its account (#299).
func TestUpdateConnectionLogin(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, _ := newConnections()
	tx := &fakeTx{}
	c.Tx = tx
	user := domain.UserID(uuid.New())
	id, err := c.Create(ctx, user, NewConnection{Provider: "garmin", Label: "Garmin", ClientID: "wrong@example.com", ClientSecret: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	acctID := accts.created[0].ID
	update := func(label, login, secret string) error {
		conn, err := c.Own(ctx, user, id)
		if err != nil {
			t.Fatal(err)
		}
		return c.Update(ctx, conn, label, login, secret)
	}

	if err := update("Garmin", " right@example.com ", ""); err != nil {
		t.Fatal(err)
	}
	if a := accts.byID[acctID]; a.ProviderAccountID != "right@example.com" || a.DisplayLabel != "right@example.com" {
		t.Fatalf("account not renamed: %+v", a)
	}
	if cfg := cfgs.byID[id]; cfg.ClientID != "right@example.com" || tx.n != 1 {
		t.Fatalf("connection %+v, %d transactions", cfg, tx.n)
	}

	// Same login (or none given): the account is left alone.
	kept := accts.byID[acctID]
	kept.DisplayLabel = "kept"
	accts.byID[acctID] = kept
	for _, login := range []string{"right@example.com", ""} {
		if err := update("Renamed", login, "new-pw"); err != nil {
			t.Fatal(err)
		}
	}
	if a := accts.byID[acctID]; a.DisplayLabel != "kept" {
		t.Fatalf("unchanged login renamed the account: %+v", a)
	}
	if cfg := cfgs.byID[id]; cfg.Label != "Renamed" || cfg.ClientSecret != "new-pw" {
		t.Fatalf("connection %+v", cfg)
	}

	// A login another of the user's accounts on the pool holds: refused, nothing written.
	other, _ := c.Create(ctx, user, NewConnection{Provider: "garmin", ClientID: "taken@example.com", ClientSecret: "pw"})
	before, beforeCfg := accts.byID[acctID], cfgs.byID[id]
	err = update("Garmin", "taken@example.com", "")
	if k := actionKind(err); k != port.ActionErrorInvalid || !strings.Contains(err.Error(), "another of your Garmin accounts") {
		t.Fatalf("collision: kind %v, %v", k, err)
	}
	if accts.byID[acctID].ProviderAccountID != before.ProviderAccountID || cfgs.byID[id].ClientID != beforeCfg.ClientID {
		t.Fatalf("collision left a partial write: %+v / %+v", accts.byID[acctID], cfgs.byID[id])
	}
	if cfgs.byID[other].ClientID != "taken@example.com" {
		t.Fatal("other connection changed")
	}

	// Any other rename failure propagates, also with nothing written.
	accts.failRename = errors.New("db down")
	if err := update("Garmin", "new@example.com", ""); err == nil || actionKind(err) == port.ActionErrorInvalid {
		t.Fatalf("rename failure: %v", err)
	}
	if accts.byID[acctID].ProviderAccountID != before.ProviderAccountID || cfgs.byID[id].ClientID != beforeCfg.ClientID {
		t.Fatalf("rename failure left a partial write: %+v / %+v", accts.byID[acctID], cfgs.byID[id])
	}
}

// A login change needs the provider to tell credential from OAuth accounts;
// a label-only edit does not.
func TestUpdateConnectionUnknownProvider(t *testing.T) {
	ctx := context.Background()
	c, cfgs, _, _ := newConnections()
	user := domain.UserID(uuid.New())
	id, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: user, Provider: "gone", ClientID: "old"})
	conn, _ := c.Own(ctx, user, id)
	if k := actionKind(c.Update(ctx, conn, "", "new", "")); k != port.ActionErrorInvalid {
		t.Fatalf("login change: kind %v", k)
	}
	if cfgs.byID[id].ClientID != "old" {
		t.Fatal("connection written")
	}
	if err := c.Update(ctx, conn, "Renamed", "", ""); err != nil || cfgs.byID[id].Label != "Renamed" {
		t.Fatalf("label edit: %v", err)
	}
}

// An OAuth account's id is the provider's user id, not the app's client_id.
func TestUpdateOAuthConnectionKeepsAccount(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, _ := newConnections()
	user := domain.UserID(uuid.New())
	strava, _ := c.OAuthProvider(ctx, "strava")
	id, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: user, Provider: "strava", ClientID: "app1"})
	acctID, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code"}, "")
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := c.Own(ctx, user, id)
	if err := c.Update(ctx, conn, "", "app2", ""); err != nil {
		t.Fatal(err)
	}
	if a := accts.byID[acctID]; a.ProviderAccountID != "4242" || a.DisplayLabel != "Strava" {
		t.Fatalf("oauth account changed: %+v", a)
	}
	if cfgs.byID[id].ClientID != "app2" {
		t.Fatal("client_id not saved")
	}
}

// New credentials clear a credential account's auth_invalid flag; a
// label-only edit does not.
func TestUpdateConnectionReactivates(t *testing.T) {
	ctx := context.Background()
	c, _, accts, _ := newConnections()
	user := domain.UserID(uuid.New())
	id, err := c.Create(ctx, user, NewConnection{Provider: "garmin", ClientID: "me@example.com", ClientSecret: "old"})
	if err != nil {
		t.Fatal(err)
	}
	acctID := accts.created[0].ID
	flag := func() {
		a := accts.byID[acctID]
		a.Status, a.StatusReason = domain.ExternalAccountStatusAuthInvalid, "login_rejected"
		accts.byID[acctID] = a
	}
	update := func(label, login, secret string) {
		t.Helper()
		conn, _ := c.Own(ctx, user, id)
		if err := c.Update(ctx, conn, label, login, secret); err != nil {
			t.Fatal(err)
		}
	}

	flag()
	update("Renamed", "", "")
	if accts.byID[acctID].Status != domain.ExternalAccountStatusAuthInvalid {
		t.Fatal("label edit reactivated the account")
	}
	update("", "", "new-pw")
	if a := accts.byID[acctID]; a.Status != domain.ExternalAccountStatusActive || a.StatusReason != "" {
		t.Fatalf("new password: %q/%q", a.Status, a.StatusReason)
	}
	flag()
	update("", "other@example.com", "")
	if accts.byID[acctID].Status != domain.ExternalAccountStatusActive {
		t.Fatal("new login did not reactivate the account")
	}

	// The flag cannot be checked: the edit fails rather than half-applies.
	flag()
	accts.failList = errors.New("db down")
	conn, _ := c.Own(ctx, user, id)
	if err := c.Update(ctx, conn, "", "", "newer-pw"); err == nil {
		t.Fatal("edit succeeded without reactivating")
	}
}

// An OAuth account's token is not replaced by new app credentials; only a
// reconnect clears its flag.
func TestUpdateOAuthConnectionKeepsFlag(t *testing.T) {
	ctx := context.Background()
	c, cfgs, accts, _ := newConnections()
	user := domain.UserID(uuid.New())
	strava, _ := c.OAuthProvider(ctx, "strava")
	id, _ := cfgs.Create(ctx, domain.UserProviderConfig{UserID: user, Provider: "strava", ClientID: "app1"})
	acctID, err := c.Complete(ctx, user, strava, id, port.CodeExchange{Code: "code"}, "")
	if err != nil {
		t.Fatal(err)
	}
	a := accts.byID[acctID]
	a.Status = domain.ExternalAccountStatusAuthInvalid
	accts.byID[acctID] = a
	conn, _ := c.Own(ctx, user, id)
	if err := c.Update(ctx, conn, "", "app2", "secret2"); err != nil {
		t.Fatal(err)
	}
	if accts.byID[acctID].Status != domain.ExternalAccountStatusAuthInvalid {
		t.Fatal("app credential edit cleared the oauth account's flag")
	}
}

func TestWorkerTokens(t *testing.T) {
	ctx := context.Background()
	cfgs, accts, toks, bus := &fakeConfigs{}, &fakeAccounts{}, &fakeTokens{}, &fakeBus{}
	connID, _ := cfgs.Create(ctx, domain.UserProviderConfig{Provider: "strava", ClientID: "cid", ClientSecret: "sec"})
	acct := newAccount(accts, domain.UserID(uuid.New()))
	acct.ConnectionID = &connID
	accts.byID[acct.ID] = acct
	_ = toks.StoreToken(ctx, acct.ID, port.StoreTokenInput{State: port.TokenState{AccessToken: "at"}})
	w := &WorkerTokens{Tokens: toks, Accounts: accts, Configs: cfgs, Bus: bus, Log: discard}

	got, err := w.Get(ctx, "strava", acct.ID)
	if err != nil || got.State.AccessToken != "at" || got.ClientID != "cid" || got.ClientSecret != "sec" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := w.Get(ctx, "strava", domain.ExternalAccountID(uuid.New())); !errors.Is(err, port.ErrTokenAccountNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
	if _, err := w.Get(ctx, "garmin", acct.ID); !errors.Is(err, ErrWrongProvider) {
		t.Fatalf("other provider: %v", err)
	}
	if err := w.Store(ctx, "garmin", acct.ID, port.StoreTokenInput{State: port.TokenState{AccessToken: "x"}}); !errors.Is(err, ErrWrongProvider) || toks.stored[acct.ID].AccessToken != "at" {
		t.Fatalf("other provider store: %v %v", err, toks.stored)
	}
	if err := w.MarkNeedsReauth(ctx, "garmin", acct.ID, port.NeedsReauthInput{}); !errors.Is(err, ErrWrongProvider) || len(toks.flagged) != 0 {
		t.Fatalf("other provider reauth: %v %v", err, toks.flagged)
	}
	prev := time.Now().Truncate(time.Second)
	if err := w.MarkNeedsReauth(ctx, "strava", acct.ID, port.NeedsReauthInput{PreviousExpiresAt: prev}); err != nil || toks.flagged[acct.ID] != "refresh_failed" {
		t.Fatalf("needs reauth: %v %v", err, toks.flagged)
	}
	if !toks.lastReauth.PreviousExpiresAt.Equal(prev) {
		t.Fatalf("previous expiry not passed on: %+v", toks.lastReauth)
	}
	if len(bus.sent) != 1 || bus.sent[0] != (published{needsReauthSubject, "reauth:" + acct.ID.String()}) {
		t.Fatalf("event %v", bus.sent)
	}
	// A report that changes nothing announces nothing.
	if err := w.MarkNeedsReauth(ctx, "strava", acct.ID, port.NeedsReauthInput{Reason: "again"}); err != nil || len(bus.sent) != 1 {
		t.Fatalf("repeated report: %v, %d events", err, len(bus.sent))
	}
	if email, pw, err := w.Login(ctx, "strava", acct.ID); err != nil || email != "cid" || pw != "sec" {
		t.Fatalf("login: %q %q %v", email, pw, err)
	}
	if _, _, err := w.Login(ctx, "strava", domain.ExternalAccountID(uuid.New())); !errors.Is(err, ErrAccountGone) {
		t.Fatalf("gone: %v", err)
	}
	if _, pw, err := w.Login(ctx, "garmin", acct.ID); !errors.Is(err, ErrWrongProvider) || pw != "" {
		t.Fatalf("other provider login: %q %v", pw, err)
	}
	acct.Status = domain.ExternalAccountStatusAuthInvalid
	accts.byID[acct.ID] = acct
	if _, pw, err := w.Login(ctx, "strava", acct.ID); !errors.Is(err, ErrNeedsReauth) || pw != "" {
		t.Fatalf("flagged login: %q %v", pw, err)
	}
}

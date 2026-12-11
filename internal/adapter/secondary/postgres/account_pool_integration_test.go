//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/opencairn-org/cairn-core/internal/auth"
	"github.com/opencairn-org/cairn-core/internal/domain"
)

func TestExternalAccounts_OneConnectionPerPool(t *testing.T) {
	ctx, pool := requirePool(t)
	userID := seedUser(t)
	accts := NewExternalAccountRepo(pool, 0, 0)
	gear := NewGearRepo(pool)
	pa := "pool-" + userID.String()[:8]
	create := func(worker string) domain.ExternalAccountID {
		t.Helper()
		id, err := accts.CreateAccount(ctx, domain.ExternalAccount{UserID: userID, Provider: "garmin", ProviderAccountID: pa, AssignedWorkerName: worker})
		if err != nil {
			t.Fatalf("CreateAccount(%q): %v", worker, err)
		}
		return id
	}

	legacy := create("")        // pre-0.5 row, no pool
	api := create("garmin-api") // adopts the legacy row
	if api != legacy {
		t.Fatalf("legacy row not adopted: %s vs %s", api, legacy)
	}
	fit := create("garmin-fit")
	if fit == api {
		t.Fatal("second pool reused the first connection")
	}
	if again := create("garmin-fit"); again != fit {
		t.Fatalf("re-connect created a new row: %s vs %s", again, fit)
	}

	for worker, want := range map[string]domain.ExternalAccountID{"garmin-api": api, "garmin-fit": fit} {
		got, err := accts.FindByProviderAndExternalID(ctx, "garmin", pa, "", worker)
		if err != nil || got.ID != want {
			t.Errorf("lookup for %s = %v/%v, want %s", worker, got.ID, err, want)
		}
	}
	if _, err := accts.FindByProviderAndExternalID(ctx, "garmin", pa, "", ""); err != nil {
		t.Errorf("pool-less lookup: %v", err)
	}
	if err := accts.SetAssignedWorker(ctx, fit, "garmin-api"); !errors.Is(err, domain.ErrPoolTaken) {
		t.Errorf("moving onto a taken pool: %v", err)
	}

	// Gear refs of the two connections are siblings.
	if err := gear.UpsertExternalRef(ctx, domain.GearExternalRef{Provider: "garmin", ExternalAccountID: api, ExternalID: "g1"}); err != nil {
		t.Fatal(err)
	}
	sibs, err := gear.ListSiblingRefs(ctx, domain.GearRefKey{Provider: "garmin", ExternalAccountID: fit, ExternalID: "g1"})
	if err != nil || len(sibs) != 1 || sibs[0].ExternalAccountID != api {
		t.Fatalf("siblings = %+v / %v", sibs, err)
	}
}

// A credential connection's login edit renames its account (#299); a login
// another account of the user holds on the same pool is refused, and inside
// InTx the connection update rolls back with it.
func TestExternalAccounts_RenameConnectionAccounts(t *testing.T) {
	ctx, pool := requirePool(t)
	userID := seedUser(t)
	sb, err := auth.NewSecretBoxFromMasterKey("dGVzdC1tYXN0ZXIta2V5LTMyLWJ5dGVzLWxvbmctISE=")
	if err != nil {
		t.Fatalf("secretbox: %v", err)
	}
	accts := NewExternalAccountRepo(pool, 0, 0)
	cfgs := NewUserProviderConfigRepo(pool, sb)
	tm := NewTxManager(pool)
	suffix := userID.String()[:8]
	link := func(login string) (domain.ConnectionID, domain.ExternalAccountID) {
		t.Helper()
		conn, err := cfgs.Create(ctx, domain.UserProviderConfig{UserID: userID, Provider: "garmin", ClientID: login, ClientSecret: "pw"})
		if err != nil {
			t.Fatalf("create connection: %v", err)
		}
		id, err := accts.CreateAccount(ctx, domain.ExternalAccount{
			UserID: userID, Provider: "garmin", ProviderAccountID: login, ConnectionID: &conn,
			DisplayLabel: login, AssignedWorkerName: "garmin-api",
		})
		if err != nil {
			t.Fatalf("create account: %v", err)
		}
		return conn, id
	}
	wrong, right, taken := "wrong-"+suffix, "right-"+suffix, "taken-"+suffix
	conn, acct := link(wrong)
	_, other := link(taken)

	if err := accts.RenameConnectionAccounts(ctx, userID, "garmin", conn, right, right); err != nil {
		t.Fatal(err)
	}
	if a, _ := accts.GetExternalAccount(ctx, acct); a.ProviderAccountID != right || a.DisplayLabel != right {
		t.Fatalf("renamed account = %+v", a)
	}

	cfg, err := cfgs.GetByID(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ClientID = taken
	err = tm.InTx(ctx, func(ctx context.Context) error {
		if err := cfgs.Update(ctx, cfg); err != nil {
			return err
		}
		return accts.RenameConnectionAccounts(ctx, userID, "garmin", conn, taken, taken)
	})
	if !errors.Is(err, domain.ErrUnique) {
		t.Fatalf("collision: %v", err)
	}
	if got, _ := cfgs.GetByID(ctx, conn); got.ClientID != wrong {
		t.Fatalf("connection update not rolled back: client_id %q", got.ClientID)
	}
	if a, _ := accts.GetExternalAccount(ctx, acct); a.ProviderAccountID != right {
		t.Fatalf("account after collision = %+v", a)
	}
	if a, _ := accts.GetExternalAccount(ctx, other); a.ProviderAccountID != taken {
		t.Fatalf("other account changed: %+v", a)
	}
}

package view

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/port"
)

type errPolicies struct {
	port.VisibilityRepo
	zones []domain.PrivacyZone
	err   error
}

func (e errPolicies) ListPrivacyZones(context.Context, domain.UserID) ([]domain.PrivacyZone, error) {
	return e.zones, e.err
}

func TestOwnerZonesFailsClosedOnError(t *testing.T) {
	owner := domain.UserID(uuid.New())

	v := NewVisibility(nil, nil, errPolicies{err: errors.New("db down")})
	zones := v.OwnerZones(context.Background(), owner, false)
	if len(zones) == 0 || !domain.PointInAnyZone(zones, 52.5, 13.4) {
		t.Fatalf("a load error must fail closed with a masking zone, got %v", zones)
	}

	// An owner read is never masked.
	if z := v.OwnerZones(context.Background(), owner, true); z != nil {
		t.Fatalf("owner read must not be masked, got %v", z)
	}

	// A successful load returns exactly the stored zones.
	real := []domain.PrivacyZone{{Lat: 1, Lng: 2, RadiusM: 100}}
	v2 := NewVisibility(nil, nil, errPolicies{zones: real})
	if got := v2.OwnerZones(context.Background(), owner, false); len(got) != 1 {
		t.Fatalf("successful load must pass zones through, got %v", got)
	}
}

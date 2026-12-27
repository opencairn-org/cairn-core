//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/port"
)

// seedLeg stores one activity with one "upload" source; ms may be nil.
func seedLeg(t *testing.T, acts *ActivityRepo, uid domain.UserID, typ domain.ActivityType, start time.Time, externalID string, ms *domain.MultisportRef) domain.ActivityID {
	t.Helper()
	ctx, _ := requirePool(t)
	now := time.Now().UTC()
	actID := domain.ActivityID(uuid.New())
	if err := acts.SaveActivity(ctx, domain.Activity{
		ID: actID, UserID: uid, Type: typ, Title: string(typ), StartTime: start, EndTime: start.Add(time.Minute),
		ElapsedDuration: time.Minute, MovingDuration: time.Minute, Timezone: "UTC", MergedAt: now,
		Privacy: domain.PrivacyPrivate, Multisport: ms,
	}); err != nil {
		t.Fatalf("save %s leg: %v", typ, err)
	}
	srcID := domain.SourceID(uuid.New())
	if err := acts.SaveSource(ctx, domain.ActivitySource{
		ID: srcID, ActivityID: actID, UserID: uid, Provider: "upload", ExternalID: externalID,
		SourceWorkerName: "w", SourceWorkerVersion: "1.0", SourceWorkerPackage: "p", Status: domain.SourceStatusActive,
		ReimportStatus: domain.ReimportStatusCurrent, ImportedAt: now, UpdatedAt: now,
		Parsed: domain.ActivitySourcePayload{
			Type: typ, StartTime: start, EndTime: start.Add(time.Minute), ElapsedDuration: time.Minute,
			MovingDuration: time.Minute, Timezone: "UTC", Multisport: ms,
		},
	}); err != nil {
		t.Fatalf("save %s source: %v", typ, err)
	}
	return actID
}

func TestActivityRepo_Multisport(t *testing.T) {
	ctx, pool := requirePool(t)
	acts := NewActivityRepo(pool)
	alice, bob := seedUser(t), seedUser(t)
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	hash := "ms-" + uuid.NewString()[:12]
	group := "upload:" + hash
	ref := func(i int) *domain.MultisportRef {
		return &domain.MultisportRef{Group: group, LegIndex: i, LegCount: 3}
	}

	// Stored out of order; the transition is a real row of its own type.
	ride := seedLeg(t, acts, alice, domain.ActivityTypeRide, start.Add(3*time.Minute), hash+"#3", ref(3))
	swim := seedLeg(t, acts, alice, domain.ActivityTypeSwim, start, hash, ref(1))
	change := seedLeg(t, acts, alice, domain.ActivityTypeTransition, start.Add(2*time.Minute), hash+"#2", ref(2))
	solo := seedLeg(t, acts, alice, domain.ActivityTypeRun, start.Add(-time.Hour), "solo-"+hash, nil)

	got, err := acts.GetActivity(ctx, change)
	if err != nil || got.Type != domain.ActivityTypeTransition || got.Multisport == nil || *got.Multisport != *ref(2) {
		t.Fatalf("transition leg round trip: %+v %v", got.Multisport, err)
	}
	if plain, err := acts.GetActivity(ctx, solo); err != nil || plain.Multisport != nil {
		t.Fatalf("activity without a group: %+v %v", plain.Multisport, err)
	}
	srcs, err := acts.ListSourcesForActivity(ctx, ride)
	if err != nil || len(srcs) != 1 || srcs[0].Parsed.Multisport == nil || *srcs[0].Parsed.Multisport != *ref(3) {
		t.Fatalf("source payload round trip: %+v %v", srcs, err)
	}

	legs, err := acts.ListMultisportLegs(ctx, alice, group)
	if err != nil || len(legs) != 3 || legs[0].ID != swim || legs[1].ID != change || legs[2].ID != ride {
		t.Fatalf("legs out of order or incomplete: %v %v", legs, err)
	}
	if other, err := acts.ListMultisportLegs(ctx, bob, group); err != nil || len(other) != 0 {
		t.Fatalf("another user sees the legs: %v %v", other, err)
	}

	// The transition appears only inside its group.
	recent, err := acts.ListRecentActivitiesForUser(ctx, alice, 50)
	if err != nil || len(recent) != 3 {
		t.Fatalf("recent list: %d activities, want 3 (%v)", len(recent), err)
	}
	ranged, err := acts.ListActivitiesForUser(ctx, alice, start.Add(-2*time.Hour), start.Add(time.Hour))
	if err != nil || len(ranged) != 3 {
		t.Fatalf("range list: %d activities, want 3 (%v)", len(ranged), err)
	}
	filtered, matched, err := acts.ListActivitiesFiltered(ctx, alice, port.ActivityListFilter{Limit: 50})
	if err != nil || len(filtered) != 3 || matched != 3 {
		t.Fatalf("filtered list: %d of %d, want 3 (%v)", len(filtered), matched, err)
	}
	for _, a := range append(append(recent, ranged...), filtered...) {
		if a.Type == domain.ActivityTypeTransition {
			t.Fatal("a list returned the transition leg")
		}
	}
	if totals, err := acts.ActivityTotals(ctx, alice); err != nil || totals.Count != 3 {
		t.Fatalf("totals count %d, want 3 (%v)", totals.Count, err)
	}

	// The same file uploaded by another user is that user's own source.
	bobSwim := seedLeg(t, acts, bob, domain.ActivityTypeSwim, start, hash, nil)
	mine, err := acts.FindUserSourceByExternalID(ctx, alice, "upload", nil, hash)
	if err != nil || mine.ActivityID != swim {
		t.Fatalf("alice's lookup: %v %v", mine.ActivityID, err)
	}
	theirs, err := acts.FindUserSourceByExternalID(ctx, bob, "upload", nil, hash)
	if err != nil || theirs.ActivityID != bobSwim {
		t.Fatalf("bob's lookup: %v %v", theirs.ActivityID, err)
	}
	if _, err := acts.FindUserSourceByExternalID(ctx, seedUser(t), "upload", nil, hash); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a third user resolves someone else's upload: %v", err)
	}
}

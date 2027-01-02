package domain

import (
	"testing"

	"github.com/google/uuid"
)

func TestProjectActivityGatesSummary(t *testing.T) {
	dist := 12345.0
	a := Activity{ID: ActivityID(uuid.New()), Title: "Secret ride", Type: ActivityTypeRide}
	a.Summary.DistanceM = &dist
	// Granted map but NOT summary: title and distance must not leak.
	only := CategorySet{CategoryMap: true}
	p := ProjectActivity(a, only, nil)
	if p.Title != "" || p.DistanceM != nil {
		t.Fatalf("summary leaked without the category: title=%q dist=%v", p.Title, p.DistanceM)
	}
	if !p.MapVisible {
		t.Fatal("granted map category should still be visible")
	}
	// With summary granted, the fields are present.
	p = ProjectActivity(a, CategorySet{CategorySummary: true}, nil)
	if p.Title != "Secret ride" || p.DistanceM == nil {
		t.Fatalf("summary not rendered when granted: %+v", p)
	}
}

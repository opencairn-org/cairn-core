package rest

import (
	"testing"

	"github.com/opencairn-org/cairn-core/internal/domain"
)

func TestDashFeedActivityOfNamesTheMultisportEvent(t *testing.T) {
	leg := domain.Activity{Multisport: &domain.MultisportRef{Group: "fit:1:2", LegIndex: 3, LegCount: 5}}
	got := dashFeedActivityOf(leg, false)
	if got.MultisportGroup != "fit:1:2" || got.MultisportLeg != 3 || got.MultisportLegs != 5 {
		t.Fatalf("leg = %q %d/%d, want fit:1:2 3/5", got.MultisportGroup, got.MultisportLeg, got.MultisportLegs)
	}

	// An activity outside any event carries none of it.
	alone := dashFeedActivityOf(domain.Activity{}, false)
	if alone.MultisportGroup != "" || alone.MultisportLeg != 0 || alone.MultisportLegs != 0 {
		t.Fatalf("alone = %q %d/%d, want nothing", alone.MultisportGroup, alone.MultisportLeg, alone.MultisportLegs)
	}
}

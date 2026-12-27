package match

import "testing"

// A transition overlaps the legs around it; it must pair with nothing else,
// not even with a class that otherwise matches any sport.
func TestSportsCompatible_TransitionOnlyWithTransition(t *testing.T) {
	for _, other := range []string{"run", "ride", "workout", "", "other"} {
		if sportsCompatible("transition", other) || sportsCompatible(other, "Transition") {
			t.Errorf("transition is compatible with %q", other)
		}
	}
	if !sportsCompatible("transition", "Transition") {
		t.Error("two transitions are not compatible")
	}
	if !sportsCompatible("workout", "run") || !sportsCompatible("hike", "walk") {
		t.Error("existing compatibility changed")
	}
}

package main

import (
	"errors"
	"testing"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
	"github.com/opencairn-org/cairn-core/internal/fileimport"
	"github.com/opencairn-org/cairn-core/internal/port"
)

func TestUploadLegsFitQuota(t *testing.T) {
	leg := func(typ cairnv1.ActivityType) fileimport.Leg {
		return fileimport.Leg{Payload: &cairnv1.ActivitySourcePayload{Type: typ}}
	}
	// swim, transition, ride, transition, run: three countable legs.
	tri := []fileimport.Leg{
		leg(cairnv1.ActivityType_ACTIVITY_TYPE_SWIM), leg(cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION),
		leg(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE), leg(cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION),
		leg(cairnv1.ActivityType_ACTIVITY_TYPE_RUN),
	}
	room := func(n int) *int { return &n }
	if err := uploadLegsFitQuota(tri, nil); err != nil {
		t.Errorf("unlimited: %v", err)
	}
	if err := uploadLegsFitQuota(tri, room(3)); err != nil {
		t.Errorf("transitions counted against the quota: %v", err)
	}
	err := uploadLegsFitQuota(tri, room(2))
	var ae *port.ActionError
	if !errors.As(err, &ae) || ae.Kind != port.ActionErrorQuota {
		t.Errorf("three legs into two slots: %v", err)
	}
	// A single activity is gated by the caller, never here.
	if err := uploadLegsFitQuota(tri[:1], room(0)); err != nil {
		t.Errorf("single activity: %v", err)
	}
}

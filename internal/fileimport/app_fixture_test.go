package fileimport

import (
	"math"
	"os"
	"testing"
	"time"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

// testdata/cairn-app-triathlon.fit is written by the Cairn app's recorder
// (cairn-kmp, FitWriterTest: a swim with two laps, a transition, a ride with
// a 30 s pause, a transition, a run). The app's tests pin the same bytes, so
// this test fails when core stops reading what the app writes.
func TestParseAppRecordedTriathlon(t *testing.T) {
	raw, err := os.ReadFile("testdata/cairn-app-triathlon.fit")
	if err != nil {
		t.Fatal(err)
	}
	legs, err := Parse("recording.fit", raw)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	want := []struct {
		typ             cairnv1.ActivityType
		from            int // seconds after start
		elapsed, moving int
		laps            int
		distance        float64
	}{
		{cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, 0, 120, 120, 2, 116},
		{cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION, 120, 30, 30, 1, 0},
		{cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, 150, 240, 210, 1, 1664},
		{cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION, 390, 20, 20, 1, 0},
		{cairnv1.ActivityType_ACTIVITY_TYPE_RUN, 410, 120, 120, 1, 360},
	}
	if len(legs) != len(want) {
		t.Fatalf("%d legs, want %d", len(legs), len(want))
	}
	for i, w := range want {
		p := legs[i].Payload
		if p.GetType() != w.typ || !p.GetStartTime().AsTime().Equal(start.Add(time.Duration(w.from)*time.Second)) {
			t.Errorf("leg %d: %v at %v", i+1, p.GetType(), p.GetStartTime().AsTime())
		}
		if e, m := p.GetElapsedDuration().AsDuration(), p.GetMovingDuration().AsDuration(); e != time.Duration(w.elapsed)*time.Second || m != time.Duration(w.moving)*time.Second {
			t.Errorf("leg %d: elapsed %v moving %v, want %ds and %ds", i+1, e, m, w.elapsed, w.moving)
		}
		if len(p.GetLaps()) != w.laps {
			t.Errorf("leg %d: %d laps, want %d", i+1, len(p.GetLaps()), w.laps)
		}
		if d := p.GetSummary().GetDistanceM(); math.Abs(d-w.distance) > 1 {
			t.Errorf("leg %d: distance %.1f, want about %.0f", i+1, d, w.distance)
		}
		if int(p.GetMultisportLegIndex()) != i+1 || p.GetMultisportLegCount() != 5 || p.GetTimezone() != "Etc/GMT-2" {
			t.Errorf("leg %d: numbered %d of %d, zone %q", i+1, p.GetMultisportLegIndex(), p.GetMultisportLegCount(), p.GetTimezone())
		}
	}
	swim, ride := legs[0], legs[2]
	if swim.Payload.GetDiscipline() != cairnv1.Discipline_DISCIPLINE_SWIM_OPEN_WATER {
		t.Errorf("swim discipline %v", swim.Payload.GetDiscipline())
	}
	if l := swim.Payload.GetLaps(); l[0].GetElapsedDuration().AsDuration() != time.Minute || math.Abs(l[1].GetDistanceM()-60) > 1.5 {
		t.Errorf("swim laps: %v", l)
	}
	st := ride.Stream
	if st.GetSampleCount() != 210 || st.GetDistanceM()[0] != 0 || math.Abs(st.GetLatitude()[0]-47.0011) > 0.001 ||
		st.GetSpeedMps()[0] != 8 || math.Abs(st.GetAltitudeM()[0]-415) > 0.3 {
		t.Errorf("ride stream: %d samples, first d=%v lat=%v v=%v alt=%v", st.GetSampleCount(),
			st.GetDistanceM()[0], st.GetLatitude()[0], st.GetSpeedMps()[0], st.GetAltitudeM()[0])
	}
}

// testdata/cairn-app-indoor.fit is the app's recording of a workout without a
// position (FitWriterTest: 100 s with a pause from 40 to 60 s and a manual lap
// at 80 s): sessions, laps and timer events, and not one record.
func TestParseAppRecordedWithoutPosition(t *testing.T) {
	raw, err := os.ReadFile("testdata/cairn-app-indoor.fit")
	if err != nil {
		t.Fatal(err)
	}
	legs, err := Parse("recording.fit", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 1 {
		t.Fatalf("%d legs, want 1", len(legs))
	}
	p := legs[0].Payload
	start := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	if p.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT || !p.GetStartTime().AsTime().Equal(start) {
		t.Errorf("%v at %v", p.GetType(), p.GetStartTime().AsTime())
	}
	if e, m := p.GetElapsedDuration().AsDuration(), p.GetMovingDuration().AsDuration(); e != 100*time.Second || m != 80*time.Second {
		t.Errorf("elapsed %v moving %v, want 100s and 80s", e, m)
	}
	if len(p.GetLaps()) != 2 || p.GetTimezone() != "Etc/GMT-1" || p.GetMultisportGroup() != "" {
		t.Errorf("%d laps, zone %q, group %q", len(p.GetLaps()), p.GetTimezone(), p.GetMultisportGroup())
	}
	if legs[0].Stream != nil {
		t.Error("a stream without records")
	}
}

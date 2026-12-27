package fileimport

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/tormoder/fit"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

var t0 = time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)

// fitBuilder assembles an activity FIT file message by message.
type fitBuilder struct {
	t   *testing.T
	f   *fit.File
	act *fit.ActivityFile
}

func newFIT(t *testing.T) *fitBuilder {
	t.Helper()
	f, err := fit.NewFile(fit.FileTypeActivity, fit.NewHeader(fit.V20, true))
	if err != nil {
		t.Fatal(err)
	}
	f.FileId.Type = fit.FileTypeActivity
	f.FileId.Manufacturer = fit.ManufacturerDevelopment
	f.FileId.TimeCreated = t0
	act, err := f.Activity()
	if err != nil {
		t.Fatal(err)
	}
	return &fitBuilder{t: t, f: f, act: act}
}

// records adds one record per second over [from, to] seconds after t0, moving
// north; dist is the distance counter at the first record. gps=false leaves
// the position out.
func (b *fitBuilder) records(from, to int, dist float64, gps bool) {
	for s := from; s <= to; s++ {
		r := fit.NewRecordMsg()
		r.Timestamp = t0.Add(time.Duration(s) * time.Second)
		if gps {
			r.PositionLat = fit.NewLatitudeDegrees(47 + float64(s)*0.00003)
			r.PositionLong = fit.NewLongitudeDegrees(8)
		}
		r.Distance = uint32((dist + float64(s-from)*3) * 100)
		r.Speed = 3000
		r.Altitude = uint16((400 + 500) * 5)
		b.act.Records = append(b.act.Records, r)
	}
}

func (b *fitBuilder) session(from, to int, sport fit.Sport, sub fit.SubSport) {
	s := fit.NewSessionMsg()
	s.StartTime = t0.Add(time.Duration(from) * time.Second)
	s.Timestamp = t0.Add(time.Duration(to) * time.Second)
	s.Sport, s.SubSport = sport, sub
	s.TotalElapsedTime = uint32((to - from) * 1000)
	b.act.Sessions = append(b.act.Sessions, s)
}

func (b *fitBuilder) lap(from, to int, timerS int) {
	l := fit.NewLapMsg()
	l.StartTime = t0.Add(time.Duration(from) * time.Second)
	l.Timestamp = t0.Add(time.Duration(to) * time.Second)
	l.TotalElapsedTime = uint32((to - from) * 1000)
	l.TotalTimerTime = uint32(timerS * 1000)
	l.TotalDistance = uint32(timerS * 3 * 100)
	b.act.Laps = append(b.act.Laps, l)
}

func (b *fitBuilder) timer(at int, typ fit.EventType) {
	e := fit.NewEventMsg()
	e.Timestamp = t0.Add(time.Duration(at) * time.Second)
	e.Event, e.EventType = fit.EventTimer, typ
	b.act.Events = append(b.act.Events, e)
}

// finish writes the activity message with a clock offset of utcOffset.
func (b *fitBuilder) finish(end int, utcOffset time.Duration) []byte {
	b.t.Helper()
	am := fit.NewActivityMsg()
	am.Timestamp = t0.Add(time.Duration(end) * time.Second)
	am.LocalTimestamp = am.Timestamp.Add(utcOffset)
	am.NumSessions = uint16(len(b.act.Sessions)) //nolint:gosec // test data
	am.Event, am.EventType = fit.EventActivity, fit.EventTypeStop
	b.act.Activity = am
	var buf bytes.Buffer
	if err := fit.Encode(&buf, b.f, binary.LittleEndian); err != nil {
		b.t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseFITLapsPausesAndZone(t *testing.T) {
	b := newFIT(t)
	// 0-60 s moving, paused 60-90 s, 90-120 s moving; a GPS dropout at the end.
	b.records(0, 60, 0, true)
	b.records(90, 110, 180, true)
	b.records(111, 120, 243, false)
	b.timer(0, fit.EventTypeStart)
	b.timer(60, fit.EventTypeStopAll)
	b.timer(90, fit.EventTypeStart)
	b.timer(120, fit.EventTypeStopAll)
	b.lap(0, 90, 60)
	b.lap(90, 120, 30)
	b.session(0, 120, fit.SportCycling, fit.SubSportGravelCycling)
	p, st := parseOne(t, "ride.fit", b.finish(120, 2*time.Hour))

	if p.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_RIDE || p.GetDiscipline() != cairnv1.Discipline_DISCIPLINE_RIDE_GRAVEL {
		t.Errorf("classification: %v %v", p.GetType(), p.GetDiscipline())
	}
	if e, m := p.GetElapsedDuration().AsDuration(), p.GetMovingDuration().AsDuration(); e != 120*time.Second || m != 90*time.Second {
		t.Errorf("elapsed %v moving %v, want 2m0s and 1m30s", e, m)
	}
	if p.GetTimezone() != "Etc/GMT-2" {
		t.Errorf("timezone %q, want Etc/GMT-2", p.GetTimezone())
	}
	laps := p.GetLaps()
	if len(laps) != 2 {
		t.Fatalf("%d laps, want 2", len(laps))
	}
	second := laps[1]
	if second.GetIndex() != 2 || !second.GetStartTime().AsTime().Equal(t0.Add(90*time.Second)) ||
		second.GetMovingDuration().AsDuration() != 30*time.Second || second.GetDistanceM() != 90 {
		t.Errorf("lap 2: %v", second)
	}
	if first := laps[0]; first.GetElapsedDuration().AsDuration() != 90*time.Second || first.GetMovingDuration().AsDuration() != 60*time.Second {
		t.Errorf("lap 1 durations: %v", first)
	}
	// The dropout is a gap, never latitude 0.
	n := int(st.GetSampleCount())
	if lat := st.GetLatitude(); len(lat) != n || !math.IsNaN(lat[n-1]) || math.IsNaN(lat[0]) {
		t.Errorf("latitude gap: first %v last %v", lat[0], lat[n-1])
	}
	if d := p.GetSummary().GetDistanceM(); d != 270 {
		t.Errorf("distance %v, want 270 (file counter)", d)
	}
	if st.GetSpeedMps()[0] != 3 || st.GetAltitudeM()[0] != 400 {
		t.Errorf("speed/altitude: %v %v", st.GetSpeedMps()[0], st.GetAltitudeM()[0])
	}
}

// A session without records (recorded without a position) is still an
// activity: its start, duration, pauses and laps, and no stream.
func TestParseFITSessionWithoutRecords(t *testing.T) {
	b := newFIT(t)
	b.timer(0, fit.EventTypeStart)
	b.timer(40, fit.EventTypeStopAll)
	b.timer(60, fit.EventTypeStart)
	b.timer(100, fit.EventTypeStopAll)
	b.lap(0, 100, 80)
	b.session(0, 100, fit.SportTraining, fit.SubSportGeneric)
	legs, err := Parse("indoor.fit", b.finish(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 1 || legs[0].Stream != nil {
		t.Fatalf("%d legs, stream %v", len(legs), legs[0].Stream)
	}
	p := legs[0].Payload
	if p.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT || !p.GetStartTime().AsTime().Equal(t0) ||
		p.GetElapsedDuration().AsDuration() != 100*time.Second || p.GetMovingDuration().AsDuration() != 80*time.Second ||
		len(p.GetLaps()) != 1 {
		t.Errorf("payload: %v", p)
	}
	// Without a session there is nothing to go by.
	empty := newFIT(t)
	if _, err := Parse("empty.fit", empty.finish(10, 0)); err == nil {
		t.Error("a file without records and sessions parsed")
	}
}

func TestParseFITMultisport(t *testing.T) {
	b := newFIT(t)
	// swim 0-100, transition 100-130 (no records), ride 130-300 with a lap
	// each; the distance counter runs across the legs.
	b.records(0, 99, 0, false)
	b.records(130, 300, 297, true)
	b.session(130, 300, fit.SportCycling, fit.SubSportRoad) // out of order on purpose
	b.session(0, 100, fit.SportSwimming, fit.SubSportOpenWater)
	b.session(100, 130, fit.SportTransition, fit.SubSportSwimToBikeTransition)
	b.lap(0, 100, 100)
	b.lap(130, 200, 70)
	b.lap(200, 300, 100)
	legs, err := Parse("tri.fit", b.finish(300, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 3 {
		t.Fatalf("%d legs, want 3", len(legs))
	}
	want := []struct {
		typ      cairnv1.ActivityType
		elapsed  time.Duration
		laps     int
		samples  int32
		distance float64
	}{
		{cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, 100 * time.Second, 1, 100, 297},
		{cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION, 30 * time.Second, 0, 0, 0},
		{cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, 170 * time.Second, 2, 171, 510},
	}
	for i, w := range want {
		p, st := legs[i].Payload, legs[i].Stream
		if p.GetType() != w.typ || p.GetElapsedDuration().AsDuration() != w.elapsed || len(p.GetLaps()) != w.laps {
			t.Errorf("leg %d: %v %v %d laps", i+1, p.GetType(), p.GetElapsedDuration().AsDuration(), len(p.GetLaps()))
		}
		if int(p.GetMultisportLegIndex()) != i+1 || p.GetMultisportLegCount() != 3 {
			t.Errorf("leg %d numbered %d of %d", i+1, p.GetMultisportLegIndex(), p.GetMultisportLegCount())
		}
		if st.GetSampleCount() != w.samples || p.GetSummary().GetDistanceM() != w.distance {
			t.Errorf("leg %d: %d samples, %v m", i+1, st.GetSampleCount(), p.GetSummary().GetDistanceM())
		}
	}
	if legs[0].Payload.GetDiscipline() != cairnv1.Discipline_DISCIPLINE_SWIM_OPEN_WATER {
		t.Errorf("swim discipline %v", legs[0].Payload.GetDiscipline())
	}
	if legs[1].Stream != nil {
		t.Error("transition without records has a stream")
	}
	// The ride's laps restart at 1 and its samples at 0 s and 0 m.
	ride := legs[2]
	if ride.Payload.GetLaps()[0].GetIndex() != 1 || ride.Stream.GetTimeS()[0] != 0 || ride.Stream.GetDistanceM()[0] != 0 {
		t.Errorf("ride not rebased: lap %d, t %v, d %v", ride.Payload.GetLaps()[0].GetIndex(), ride.Stream.GetTimeS()[0], ride.Stream.GetDistanceM()[0])
	}
}

const tcxMulti = `<?xml version="1.0"?>
<TrainingCenterDatabase><Activities><MultiSportSession>
<FirstSport><Activity Sport="Other">
 <Lap StartTime="2026-06-01T08:00:00Z"><TotalTimeSeconds>50</TotalTimeSeconds><DistanceMeters>100</DistanceMeters><Track>
  <Trackpoint><Time>2026-06-01T08:00:00Z</Time><DistanceMeters>0</DistanceMeters></Trackpoint>
  <Trackpoint><Time>2026-06-01T08:01:00Z</Time><DistanceMeters>100</DistanceMeters></Trackpoint>
 </Track></Lap>
</Activity></FirstSport>
<NextSport>
 <Transition StartTime="2026-06-01T08:01:00Z"><TotalTimeSeconds>30</TotalTimeSeconds></Transition>
 <Activity Sport="Biking">
  <Lap StartTime="2026-06-01T08:01:30Z"><TotalTimeSeconds>60</TotalTimeSeconds><DistanceMeters>400</DistanceMeters>
   <AverageHeartRateBpm><Value>140</Value></AverageHeartRateBpm><Track>
   <Trackpoint><Time>2026-06-01T08:01:30Z</Time><DistanceMeters>100</DistanceMeters></Trackpoint>
   <Trackpoint><Time>2026-06-01T08:02:30Z</Time><DistanceMeters>500</DistanceMeters></Trackpoint>
  </Track></Lap>
  <Lap StartTime="2026-06-01T08:02:30Z"><TotalTimeSeconds>30</TotalTimeSeconds><DistanceMeters>200</DistanceMeters><Track>
   <Trackpoint><Time>2026-06-01T08:03:00Z</Time><DistanceMeters>700</DistanceMeters></Trackpoint>
  </Track></Lap>
 </Activity>
</NextSport>
</MultiSportSession></Activities></TrainingCenterDatabase>`

func TestParseTCXMultisportAndLaps(t *testing.T) {
	legs, err := Parse("tri.tcx", []byte(tcxMulti))
	if err != nil {
		t.Fatal(err)
	}
	if len(legs) != 3 {
		t.Fatalf("%d legs, want 3", len(legs))
	}
	first, transition, ride := legs[0].Payload, legs[1].Payload, legs[2].Payload
	if first.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT || first.GetMovingDuration().AsDuration() != 50*time.Second ||
		first.GetElapsedDuration().AsDuration() != 60*time.Second {
		t.Errorf("first leg: %v moving %v elapsed %v", first.GetType(), first.GetMovingDuration().AsDuration(), first.GetElapsedDuration().AsDuration())
	}
	if transition.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION || transition.GetElapsedDuration().AsDuration() != 30*time.Second ||
		transition.GetMultisportLegIndex() != 2 {
		t.Errorf("transition: %v %v leg %d", transition.GetType(), transition.GetElapsedDuration().AsDuration(), transition.GetMultisportLegIndex())
	}
	if ride.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_RIDE || len(ride.GetLaps()) != 2 || ride.GetSummary().GetDistanceM() != 600 {
		t.Errorf("ride: %v, %d laps, %v m", ride.GetType(), len(ride.GetLaps()), ride.GetSummary().GetDistanceM())
	}
	lap := ride.GetLaps()[0]
	if lap.GetAvgHeartRateBpm() != 140 || lap.GetDistanceM() != 400 || lap.GetIndex() != 1 {
		t.Errorf("ride lap 1: %v", lap)
	}
}

func TestParseTCXSingleKeepsLaps(t *testing.T) {
	p, _ := parseOne(t, "run.tcx", []byte(tcx))
	if len(p.GetLaps()) != 0 {
		t.Errorf("a lap without StartTime was placed: %v", p.GetLaps())
	}
	if p.GetMovingDuration().AsDuration() != time.Minute {
		t.Errorf("moving %v", p.GetMovingDuration().AsDuration())
	}
}

func TestKindFromLabel(t *testing.T) {
	for label, want := range map[string]cairnv1.ActivityType{
		"Rowing":               cairnv1.ActivityType_ACTIVITY_TYPE_ROW,
		"cross_country_skiing": cairnv1.ActivityType_ACTIVITY_TYPE_SKI,
		"Snowboarding":         cairnv1.ActivityType_ACTIVITY_TYPE_SNOWBOARD,
		"wheelchair_push_walk": cairnv1.ActivityType_ACTIVITY_TYPE_WHEELCHAIR,
		"Transition":           cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION,
		"yoga":                 cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT,
	} {
		if got := kindFromLabel(label).typ; got != want {
			t.Errorf("%s: %v, want %v", label, got, want)
		}
	}
}

func TestZoneForOffset(t *testing.T) {
	for offset, want := range map[time.Duration]string{
		0: "UTC", 2 * time.Hour: "Etc/GMT-2", -5 * time.Hour: "Etc/GMT+5",
		330 * time.Minute: "Asia/Kolkata", 17 * time.Minute: "UTC",
	} {
		if got := zoneForOffset(offset); got != want {
			t.Errorf("%v: %q, want %q", offset, got, want)
		}
	}
}

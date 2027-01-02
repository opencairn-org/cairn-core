package fileimport

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/tormoder/fit"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

// ---------------------------------------------------------------------------
// FIT (Garmin/Wahoo/etc. binary)
//
// One leg per session. Records, laps and timer events are attributed to the
// session whose time window holds them; a file with one session (or none)
// stays one activity over all its records.
// ---------------------------------------------------------------------------

func parseFIT(raw []byte) ([]Leg, error) {
	f, err := fit.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("fit: %w", err)
	}
	act, err := f.Activity()
	if err != nil {
		return nil, fmt.Errorf("fit: not an activity file: %w", err)
	}
	records := fitRecords(act)
	if len(records) > MaxTrackPoints {
		return nil, ErrTooManyPoints
	}
	sessions := fitSessions(act)
	tz := fitTimezone(act.Activity)
	if len(sessions) < 2 {
		leg, err := fitSingleLeg(act, records, sessions, tz)
		if err != nil {
			return nil, err
		}
		return []Leg{leg}, nil
	}

	var legs []Leg
	for i, session := range sessions {
		var next time.Time // exclusive bound for attribution; zero for the last
		if i+1 < len(sessions) {
			next = sessions[i+1].StartTime
		}
		if leg, ok := fitSessionLeg(act, records, session, next, tz); ok {
			legs = append(legs, leg)
		}
	}
	if len(legs) == 0 {
		return nil, fmt.Errorf("fit: no session with a duration")
	}
	return numberLegs(legs), nil
}

// fitRecords returns the timestamped records in time order.
func fitRecords(act *fit.ActivityFile) []*fit.RecordMsg {
	records := make([]*fit.RecordMsg, 0, len(act.Records))
	for _, rec := range act.Records {
		if rec != nil && !rec.Timestamp.IsZero() {
			records = append(records, rec)
		}
	}
	sort.SliceStable(records, func(i, j int) bool { return records[i].Timestamp.Before(records[j].Timestamp) })
	return records
}

// fitSingleLeg is the whole file as one activity: all records, all laps.
func fitSingleLeg(act *fit.ActivityFile, records []*fit.RecordMsg, sessions []*fit.SessionMsg, tz string) (Leg, error) {
	b := newActivityBuilder("", sportKind{typ: cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT})
	var session *fit.SessionMsg
	if len(sessions) == 1 {
		session = sessions[0]
		b.kind = kindFromFIT(session.Sport, session.SubSport)
	}
	b.timezone = tz
	for _, rec := range records {
		b.add(fitRecordSample(rec))
	}
	switch {
	case len(b.pts) > 0:
		b.laps = fitLaps(act.Laps, time.Time{}, farFuture)
		b.moving = fitMoving(act.Events, session, b.pts[0].Time, b.pts[len(b.pts)-1].Time)
	case session != nil:
		// No records (recorded without a position, such as indoors): the
		// session's own start and duration make a summary-only activity.
		b.start, b.end = session.StartTime, fitSessionEnd(session, nil)
		b.laps = fitLaps(act.Laps, time.Time{}, farFuture)
		b.moving = fitMoving(act.Events, session, b.start, b.end)
	}
	return b.finish()
}

// fitSessionLeg is one session of a multisport file: the records and laps
// from its start up to the next session's start (next; zero for the last),
// with the distance counter restarted. ok is false for a session without
// duration, which says nothing.
func fitSessionLeg(act *fit.ActivityFile, records []*fit.RecordMsg, session *fit.SessionMsg, next time.Time, tz string) (Leg, bool) {
	from := session.StartTime
	to := fitSessionEnd(session, records)
	bound := farFuture
	if !next.IsZero() {
		bound = next
		if to.IsZero() || to.After(next) {
			to = next
		}
	}
	b := newActivityBuilder("", kindFromFIT(session.Sport, session.SubSport))
	b.timezone, b.start, b.end, b.rebaseDist = tz, from, to, true
	for _, rec := range records {
		if !rec.Timestamp.Before(from) && rec.Timestamp.Before(bound) {
			b.add(fitRecordSample(rec))
		}
	}
	b.laps = fitLaps(act.Laps, from, bound)
	leg, err := b.finish()
	if err != nil {
		return Leg{}, false
	}
	p := leg.Payload
	p.MovingDuration = durationpb.New(clampMoving(
		fitMoving(act.Events, session, p.GetStartTime().AsTime(), p.GetEndTime().AsTime()),
		p.GetElapsedDuration().AsDuration()))
	return leg, true
}

// farFuture is the open upper bound of the last leg's window.
var farFuture = time.Unix(1<<40, 0)

func clampMoving(moving, elapsed time.Duration) time.Duration {
	if moving <= 0 || moving > elapsed {
		return elapsed
	}
	return moving
}

// fitSessions returns the sessions that state a start, in time order.
func fitSessions(act *fit.ActivityFile) []*fit.SessionMsg {
	var out []*fit.SessionMsg
	for _, s := range act.Sessions {
		if s != nil && !s.StartTime.IsZero() {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out
}

// fitSessionEnd is the session's stated end: start + total elapsed time, else
// its own timestamp, else the last record (zero when there are none).
func fitSessionEnd(s *fit.SessionMsg, records []*fit.RecordMsg) time.Time {
	if v := s.GetTotalElapsedTimeScaled(); !math.IsNaN(v) && v > 0 {
		return s.StartTime.Add(time.Duration(v * float64(time.Second)))
	}
	if s.Timestamp.After(s.StartTime) {
		return s.Timestamp
	}
	if n := len(records); n > 0 && records[n-1].Timestamp.After(s.StartTime) {
		return records[n-1].Timestamp
	}
	return time.Time{}
}

// fitMoving is the timer time within [from, to]: the elapsed time minus the
// pauses the timer events mark; without timer events the session's own total.
// Zero means unknown.
func fitMoving(events []*fit.EventMsg, session *fit.SessionMsg, from, to time.Time) time.Duration {
	if paused, ok := fitPaused(events, from, to); ok {
		return to.Sub(from) - paused
	}
	if session != nil {
		if v := session.GetTotalTimerTimeScaled(); !math.IsNaN(v) && v > 0 {
			return time.Duration(v * float64(time.Second))
		}
	}
	return 0
}

// fitPaused sums the stopped time inside [from, to]. ok is false when the
// window holds no timer event at all.
func fitPaused(events []*fit.EventMsg, from, to time.Time) (paused time.Duration, ok bool) {
	var stoppedAt time.Time
	for _, e := range fitTimerEvents(events) {
		if !e.Timestamp.Before(from) && !e.Timestamp.After(to) {
			ok = true
		}
		switch e.EventType { //nolint:exhaustive // only the timer transitions matter
		case fit.EventTypeStop, fit.EventTypeStopAll, fit.EventTypeStopDisable, fit.EventTypeStopDisableAll:
			if stoppedAt.IsZero() {
				stoppedAt = e.Timestamp
			}
		case fit.EventTypeStart:
			if !stoppedAt.IsZero() {
				paused += overlap(stoppedAt, e.Timestamp, from, to)
				stoppedAt = time.Time{}
			}
		}
	}
	if !stoppedAt.IsZero() {
		paused += overlap(stoppedAt, to, from, to) // still stopped at the end
	}
	return paused, ok
}

// fitTimerEvents returns the timer events in time order.
func fitTimerEvents(events []*fit.EventMsg) []*fit.EventMsg {
	timer := make([]*fit.EventMsg, 0, len(events))
	for _, e := range events {
		if e != nil && e.Event == fit.EventTimer && !e.Timestamp.IsZero() {
			timer = append(timer, e)
		}
	}
	sort.SliceStable(timer, func(i, j int) bool { return timer[i].Timestamp.Before(timer[j].Timestamp) })
	return timer
}

// overlap is how much of [a, b] lies inside [from, to].
func overlap(a, b, from, to time.Time) time.Duration {
	if a.Before(from) {
		a = from
	}
	if b.After(to) {
		b = to
	}
	if b.After(a) {
		return b.Sub(a)
	}
	return 0
}

// fitLaps maps the lap messages that start inside [from, before), numbered
// from 1. A single lap covering everything is how devices write "no laps",
// and is kept: the reader decides whether one lap is worth showing.
func fitLaps(laps []*fit.LapMsg, from, before time.Time) []*cairnv1.ActivityLap {
	sorted := make([]*fit.LapMsg, 0, len(laps))
	for _, l := range laps {
		if l != nil && !l.StartTime.IsZero() && !l.StartTime.Before(from) && l.StartTime.Before(before) {
			sorted = append(sorted, l)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StartTime.Before(sorted[j].StartTime) })
	out := make([]*cairnv1.ActivityLap, 0, len(sorted))
	for i, l := range sorted {
		out = append(out, fitLap(l, i+1))
	}
	return out
}

func fitLap(l *fit.LapMsg, index int) *cairnv1.ActivityLap {
	lap := &cairnv1.ActivityLap{Index: clampInt32(index), StartTime: timestamppb.New(l.StartTime.UTC())}
	elapsed := scaledSeconds(l.GetTotalElapsedTimeScaled())
	if elapsed == 0 && l.Timestamp.After(l.StartTime) {
		elapsed = l.Timestamp.Sub(l.StartTime)
	}
	timer := scaledSeconds(l.GetTotalTimerTimeScaled())
	if timer == 0 || timer > elapsed {
		timer = elapsed
	}
	lap.ElapsedDuration, lap.MovingDuration = durationpb.New(elapsed), durationpb.New(timer)
	if v := l.GetTotalDistanceScaled(); !math.IsNaN(v) {
		lap.DistanceM = &v
	}
	if v := l.GetEnhancedAvgSpeedScaled(); !math.IsNaN(v) {
		lap.AvgSpeedMps = &v
	} else if v := l.GetAvgSpeedScaled(); !math.IsNaN(v) {
		lap.AvgSpeedMps = &v
	} else if lap.DistanceM != nil && timer > 0 {
		v := *lap.DistanceM / timer.Seconds()
		lap.AvgSpeedMps = &v
	}
	fitLapAverages(l, lap)
	return lap
}

// fitLapAverages copies the lap's summary values the device filled in
// (0xFF / 0xFFFF mark an unset field).
func fitLapAverages(l *fit.LapMsg, lap *cairnv1.ActivityLap) {
	if l.AvgHeartRate != 0xFF {
		lap.AvgHeartRateBpm = int32p(int(l.AvgHeartRate))
	}
	if l.MaxHeartRate != 0xFF {
		lap.MaxHeartRateBpm = int32p(int(l.MaxHeartRate))
	}
	if l.AvgPower != 0xFFFF {
		lap.AvgPowerW = int32p(int(l.AvgPower))
	}
	if l.MaxPower != 0xFFFF {
		lap.MaxPowerW = int32p(int(l.MaxPower))
	}
	if l.AvgCadence != 0xFF {
		lap.AvgCadence = int32p(int(l.AvgCadence))
	}
	if l.TotalAscent != 0xFFFF {
		v := float64(l.TotalAscent)
		lap.ElevationGainM = &v
	}
	if l.TotalDescent != 0xFFFF {
		v := float64(l.TotalDescent)
		lap.ElevationLossM = &v
	}
}

func int32p(v int) *int32 {
	out := clampInt32(v)
	return &out
}

// scaledSeconds converts a scaled FIT seconds value; NaN (invalid) is 0.
func scaledSeconds(v float64) time.Duration {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	return time.Duration(v * float64(time.Second))
}

// fitTimezone names a zone from the activity message's local timestamp; ""
// when the file does not say. The decoder returns that field as the same
// instant in a fixed zone carrying the device's clock offset.
func fitTimezone(a *fit.ActivityMsg) string {
	if a == nil || a.Timestamp.IsZero() || a.LocalTimestamp.IsZero() {
		return ""
	}
	_, seconds := a.LocalTimestamp.Zone()
	offset := time.Duration(seconds) * time.Second
	// A device without a clock offset writes nonsense; ignore offsets no zone has.
	if offset == 0 || offset < -12*time.Hour || offset > 14*time.Hour {
		return ""
	}
	return zoneForOffset(offset)
}

// fractionalZones maps the non-whole-hour offsets in use (minutes east of UTC)
// to a zone observing them.
var fractionalZones = map[int]string{
	-570: "Pacific/Marquesas", -210: "America/St_Johns", -150: "America/St_Johns",
	210: "Asia/Tehran", 270: "Asia/Kabul", 330: "Asia/Kolkata", 345: "Asia/Kathmandu",
	390: "Asia/Yangon", 525: "Australia/Eucla", 570: "Australia/Darwin",
	630: "Australia/Adelaide", 765: "Pacific/Chatham", 825: "Pacific/Chatham",
}

// zoneForOffset names a zone for an offset east of UTC: Etc/GMT∓h for whole
// hours (POSIX inverts the sign), a zone observing a fractional offset, "UTC"
// otherwise. Same rule as the provider SDK's tz package.
func zoneForOffset(offset time.Duration) string {
	m := int(offset.Round(time.Minute) / time.Minute)
	if m%60 != 0 {
		if z, ok := fractionalZones[m]; ok {
			return z
		}
		return "UTC"
	}
	h := m / 60
	if h == 0 {
		return "UTC"
	}
	return fmt.Sprintf("Etc/GMT%+d", -h)
}

// fitRecordSample converts one FIT record, skipping invalid (sentinel) fields.
func fitRecordSample(rec *fit.RecordMsg) samplePoint {
	sp := samplePoint{Time: rec.Timestamp}
	if !rec.PositionLat.Invalid() && !rec.PositionLong.Invalid() {
		sp.HasLatLon = true
		sp.Lat = rec.PositionLat.Degrees()
		sp.Lon = rec.PositionLong.Degrees()
	}
	if v := rec.GetEnhancedAltitudeScaled(); !math.IsNaN(v) {
		sp.Alt = &v
	} else if v := rec.GetAltitudeScaled(); !math.IsNaN(v) {
		sp.Alt = &v
	}
	if v := rec.GetDistanceScaled(); !math.IsNaN(v) {
		sp.Dist = &v
	}
	if v := rec.GetEnhancedSpeedScaled(); !math.IsNaN(v) {
		sp.Speed = &v
	} else if v := rec.GetSpeedScaled(); !math.IsNaN(v) {
		sp.Speed = &v
	}
	if rec.HeartRate != 0xFF {
		hr := int(rec.HeartRate)
		sp.HR = &hr
	}
	if rec.Cadence != 0xFF {
		c := int(rec.Cadence)
		sp.Cad = &c
	}
	if rec.Power != 0xFFFF {
		p := int(rec.Power)
		sp.Power = &p
	}
	if rec.Temperature != 0x7F {
		t := float64(rec.Temperature)
		sp.Temp = &t
	}
	return sp
}

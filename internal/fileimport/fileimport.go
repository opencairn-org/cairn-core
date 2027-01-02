// Package fileimport decodes user-supplied activity input (GPX/TCX/FIT files,
// manual entries) into the typed payload the worker ingest path takes.
package fileimport

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

// MaxTrackPoints caps the samples decoded from one file. A 6.9 MiB GPX with
// 300k points decoded whole needed ~123 MB; without a ceiling a single upload
// could exhaust the server. 200k points is ~55 h at 1 Hz — well beyond any
// real activity — so legitimate files are never refused.
const MaxTrackPoints = 200_000

// ErrTooManyPoints is returned for a file over MaxTrackPoints.
var ErrTooManyPoints = errors.New("fileimport: file has too many track points")

// Ext returns the lower-cased extension (with dot) of a filename.
func Ext(filename string) string {
	if i := strings.LastIndex(filename, "."); i >= 0 {
		return strings.ToLower(filename[i:])
	}
	return ""
}

// ContentType maps a file extension to a content type for the archived raw
// blob (so a later download serves it with a sensible type).
func ContentType(ext string) string {
	switch ext {
	case ".gpx":
		return "application/gpx+xml"
	case ".tcx":
		return "application/vnd.garmin.tcx+xml"
	case ".fit":
		return "application/vnd.ant.fit"
	default:
		return "application/octet-stream"
	}
}

// Leg is one activity decoded from a file. A single-sport file has one; a
// multisport file (a FIT file with several sessions, a TCX file with several
// activities) has one per sport leg, transitions included, in time order.
// The payloads of a multi-leg file carry multisport_leg_index and
// multisport_leg_count; the caller sets multisport_group.
type Leg struct {
	Payload *cairnv1.ActivitySourcePayload
	// Stream is nil for a leg without samples.
	Stream *cairnv1.ActivityStream
}

// Parse decodes a GPX, TCX or FIT file, dispatching on extension / content sniffing.
func Parse(filename string, raw []byte) ([]Leg, error) {
	name := strings.ToLower(filename)
	head := strings.ToLower(string(raw[:min(512, len(raw))]))
	switch {
	case strings.HasSuffix(name, ".gpx") || strings.Contains(head, "<gpx"):
		return parseGPX(raw)
	case strings.HasSuffix(name, ".tcx") || strings.Contains(head, "trainingcenterdatabase"):
		return parseTCX(raw)
	case strings.HasSuffix(name, ".fit") || (len(raw) > 12 && string(raw[8:12]) == ".FIT"):
		return parseFIT(raw)
	}
	return nil, fmt.Errorf("unrecognised file type %q (supported: .gpx, .tcx, .fit)", filename)
}

// numberLegs marks the legs of a multi-leg file with their position.
func numberLegs(legs []Leg) []Leg {
	if len(legs) < 2 {
		return legs
	}
	for i, l := range legs {
		l.Payload.MultisportLegIndex = clampInt32(i + 1)
		l.Payload.MultisportLegCount = clampInt32(len(legs))
	}
	return legs
}

// ---------------------------------------------------------------------------
// GPX
// ---------------------------------------------------------------------------

type gpxPt struct {
	Lat  float64  `xml:"lat,attr"`
	Lon  float64  `xml:"lon,attr"`
	Ele  *float64 `xml:"ele"`
	Time string   `xml:"time"`
	Ext  struct {
		// Garmin TrackPointExtension (matched by local name, ignoring ns).
		HR    *int     `xml:"TrackPointExtension>hr"`
		Cad   *int     `xml:"TrackPointExtension>cad"`
		ATemp *float64 `xml:"TrackPointExtension>atemp"`
		// Power conventions vary across exporters.
		Power        *int `xml:"power"`
		PowerInWatts *int `xml:"PowerInWatts"`
	} `xml:"extensions"`
}

// gpxStream is the streamed contents of a GPX file: the first track's name and
// type, and the bounded list of track points.
type gpxStream struct {
	name, typ string
	pts       []gpxPt
}

func gpxErrf(err error) error {
	return fmt.Errorf("gpx: %w", err) //nolint:gosec // G709: encoding/xml resolves no external entities
}

// nextStartElement returns the next XML start element, or done at EOF.
func nextStartElement(dec *xml.Decoder) (xml.StartElement, bool, error) {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return xml.StartElement{}, true, nil
		}
		if err != nil {
			return xml.StartElement{}, false, gpxErrf(err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se, false, nil
		}
	}
}

// gpxTrackMeta records the first track's <name>/<type> (before any point).
func gpxTrackMeta(dec *xml.Decoder, se *xml.StartElement, s *gpxStream) error {
	var v string
	if err := dec.DecodeElement(&v, se); err != nil {
		return gpxErrf(err)
	}
	if se.Name.Local == "name" && s.name == "" {
		s.name = v
	}
	if se.Name.Local == "type" && s.typ == "" {
		s.typ = v
	}
	return nil
}

// handleGPXElement folds one start element into the stream, enforcing the cap.
func handleGPXElement(dec *xml.Decoder, se xml.StartElement, s *gpxStream, inTrk *bool) error {
	switch se.Name.Local {
	case "trk":
		*inTrk = true
	case "trkpt":
		if len(s.pts) >= MaxTrackPoints {
			return ErrTooManyPoints
		}
		var p gpxPt
		if err := dec.DecodeElement(&p, &se); err != nil {
			return gpxErrf(err)
		}
		s.pts = append(s.pts, p)
	case "name", "type":
		if *inTrk && len(s.pts) == 0 {
			return gpxTrackMeta(dec, &se, s)
		}
	}
	return nil
}

// streamGPX walks trkpt elements without building the whole parse tree, so a
// huge file cannot exhaust memory; it stops at MaxTrackPoints.
func streamGPX(raw []byte) (gpxStream, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var s gpxStream
	inTrk := false
	for {
		se, done, err := nextStartElement(dec)
		if err != nil {
			return gpxStream{}, err
		}
		if done {
			break
		}
		if err := handleGPXElement(dec, se, &s, &inTrk); err != nil {
			return gpxStream{}, err
		}
	}
	return s, nil
}

func parseGPX(raw []byte) ([]Leg, error) {
	s, err := streamGPX(raw)
	if err != nil {
		return nil, err
	}
	if len(s.pts) == 0 {
		return nil, fmt.Errorf("gpx: no track points")
	}

	b := newActivityBuilder(s.name, kindFromLabel(s.typ))
	for _, p := range s.pts {
		t, _ := time.Parse(time.RFC3339, p.Time)
		var power *int
		if p.Ext.Power != nil {
			power = p.Ext.Power
		} else if p.Ext.PowerInWatts != nil {
			power = p.Ext.PowerInWatts
		}
		b.add(samplePoint{
			Time: t, HasLatLon: true, Lat: p.Lat, Lon: p.Lon,
			Alt: p.Ele, HR: p.Ext.HR, Cad: p.Ext.Cad, Power: power, Temp: p.Ext.ATemp,
		})
	}
	leg, err := b.finish()
	if err != nil {
		return nil, err
	}
	return []Leg{leg}, nil
}

// ---------------------------------------------------------------------------
// Shared builder: points → typed payload + column stream
// ---------------------------------------------------------------------------

type samplePoint struct {
	Time      time.Time
	HasLatLon bool
	Lat, Lon  float64
	Alt       *float64
	Dist      *float64
	Speed     *float64
	HR        *int
	Cad       *int
	Power     *int
	Temp      *float64
}

type activityBuilder struct {
	name string
	kind sportKind
	pts  []samplePoint

	// Optional facts the file states beyond its samples.
	laps     []*cairnv1.ActivityLap
	timezone string
	// start/end bound the leg when the file states them (multisport legs);
	// zero means first/last sample.
	start, end time.Time
	// moving is the timer time when the file states or implies one; 0 means
	// the elapsed time.
	moving time.Duration
	// rebaseDist subtracts the first sample's distance: a leg of a file whose
	// distance counter runs across legs.
	rebaseDist bool
}

func newActivityBuilder(name string, kind sportKind) *activityBuilder {
	return &activityBuilder{name: name, kind: kind}
}

func (b *activityBuilder) add(p samplePoint) {
	if p.Time.IsZero() {
		return
	}
	b.pts = append(b.pts, p)
}

// columns accumulates the per-sample stream columns and running totals.
type columns struct {
	rebase                                        bool
	lastLat, lastLon                              float64
	hasLast                                       bool
	distBase                                      float64
	hasBase                                       bool
	lat, lon, alt, dist, speed, temp              []float64
	hr, power, cad                                []int32
	haveLL, haveAlt, haveDist                     bool
	haveSpeed, haveHR, havePow, haveCad, haveTemp bool
	cumDist                                       float64
	sumHR, cntHR, sumPow, cntPow                  float64
	elevGain                                      float64
	prevAlt                                       *float64
}

// newColumns sizes the columns. Float channels start as NaN, the wire form's
// marker for "no value at this sample" (a fix lost mid-activity must not read
// as latitude 0, longitude 0); int channels are dense.
func newColumns(n int) *columns {
	return &columns{
		lat: mkF(n), lon: mkF(n), alt: mkF(n), dist: mkF(n), speed: mkF(n),
		hr: mkI(n), power: mkI(n), cad: mkI(n),
		temp: mkF(n),
	}
}

// clampInt32 converts an int sample value, saturating at the int32 range.
func clampInt32(v int) int32 {
	return int32(max(math.MinInt32, min(v, math.MaxInt32))) //nolint:gosec // G115: clamped to int32 range
}

// addGeo records position, distance and altitude for sample i.
func (c *columns) addGeo(pts []samplePoint, i int) {
	p := pts[i]
	if p.HasLatLon {
		c.lat[i], c.lon[i] = p.Lat, p.Lon
		c.haveLL = true
		if c.hasLast {
			c.cumDist += haversine(c.lastLat, c.lastLon, p.Lat, p.Lon)
		}
		c.lastLat, c.lastLon, c.hasLast = p.Lat, p.Lon, true
	}
	if p.Dist != nil {
		if !c.hasBase {
			c.hasBase = true
			if c.rebase {
				c.distBase = *p.Dist
			}
		}
		c.dist[i] = math.Max(0, *p.Dist-c.distBase)
		c.haveDist = true
	} else if c.haveLL {
		c.dist[i] = c.cumDist
		c.haveDist = true
	}
	if p.Alt != nil {
		c.alt[i] = *p.Alt
		c.haveAlt = true
		if c.prevAlt != nil && *p.Alt > *c.prevAlt {
			c.elevGain += *p.Alt - *c.prevAlt
		}
		c.prevAlt = p.Alt
	}
}

// addSensors records speed, HR, power, cadence and temperature for sample i.
func (c *columns) addSensors(p samplePoint, i int) {
	if p.Speed != nil {
		c.speed[i] = *p.Speed
		c.haveSpeed = true
	}
	if p.HR != nil {
		c.hr[i] = clampInt32(*p.HR)
		c.haveHR = true
		c.sumHR += float64(*p.HR)
		c.cntHR++
	}
	if p.Power != nil {
		c.power[i] = clampInt32(*p.Power)
		c.havePow = true
		c.sumPow += float64(*p.Power)
		c.cntPow++
	}
	if p.Cad != nil {
		c.cad[i] = clampInt32(*p.Cad)
		c.haveCad = true
	}
	if p.Temp != nil {
		c.temp[i] = *p.Temp
		c.haveTemp = true
	}
}

// fillStream attaches the present columns to st and lists their channels.
func (c *columns) fillStream(st *cairnv1.ActivityStream) {
	var ch []cairnv1.StreamChannel
	if c.haveLL {
		st.Latitude, st.Longitude = c.lat, c.lon
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_LATITUDE, cairnv1.StreamChannel_STREAM_CHANNEL_LONGITUDE)
	}
	if c.haveAlt {
		st.AltitudeM = c.alt
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_ALTITUDE)
	}
	if c.haveDist {
		st.DistanceM = c.dist
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_DISTANCE)
	}
	if c.haveSpeed {
		st.SpeedMps = c.speed
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_SPEED)
	}
	if c.haveHR {
		st.HeartRateBpm = c.hr
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_HEART_RATE)
	}
	if c.havePow {
		st.PowerW = c.power
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_POWER)
	}
	if c.haveCad {
		st.Cadence = c.cad
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_CADENCE)
	}
	if c.haveTemp {
		st.TemperatureC = c.temp
		ch = append(ch, cairnv1.StreamChannel_STREAM_CHANNEL_TEMPERATURE)
	}
	st.Channels = ch
}

// summary derives the activity summary from the accumulated columns.
func (c *columns) summary(n int) *cairnv1.ActivitySummary {
	summary := &cairnv1.ActivitySummary{}
	if c.haveDist {
		for i := n - 1; i >= 0; i-- {
			if d := c.dist[i]; !math.IsNaN(d) {
				summary.DistanceM = &d
				break
			}
		}
	}
	if c.haveAlt {
		summary.ElevationGainM = &c.elevGain
	}
	if c.cntHR > 0 {
		v := int32(c.sumHR / c.cntHR)
		summary.AvgHeartRateBpm = &v
	}
	if c.cntPow > 0 {
		v := int32(c.sumPow / c.cntPow)
		summary.AvgPowerW = &v
	}
	return summary
}

// extend widens the stated bounds to cover [from, to].
func (b *activityBuilder) extend(from, to time.Time) {
	if b.start.IsZero() || from.Before(b.start) {
		b.start = from
	}
	if to.After(b.end) {
		b.end = to
	}
}

// finish turns the collected samples and facts into a leg. A leg without
// samples is valid when the file states its start and end.
func (b *activityBuilder) finish() (Leg, error) {
	start, end := b.start, b.end
	if len(b.pts) > 0 {
		if start.IsZero() {
			start = b.pts[0].Time
		}
		if end.IsZero() || end.Before(b.pts[len(b.pts)-1].Time) {
			end = b.pts[len(b.pts)-1].Time
		}
	}
	if start.IsZero() || !end.After(start) {
		return Leg{}, fmt.Errorf("no timestamped track points")
	}
	elapsed := end.Sub(start)
	moving := b.moving
	if moving <= 0 || moving > elapsed {
		moving = elapsed
	}
	title := b.name
	if title == "" {
		title = "Imported Activity"
	}
	tz := b.timezone
	if tz == "" {
		tz = "UTC"
	}
	payload := &cairnv1.ActivitySourcePayload{
		Type:               b.kind.typ,
		Discipline:         b.kind.discipline,
		IsEbike:            b.kind.ebike,
		IsVirtual:          b.kind.virtual,
		ProviderNativeType: b.kind.native,
		Title:              title,
		StartTime:          timestamppb.New(start.UTC()),
		EndTime:            timestamppb.New(end.UTC()),
		ElapsedDuration:    durationpb.New(elapsed),
		MovingDuration:     durationpb.New(moving),
		Timezone:           tz,
		Summary:            &cairnv1.ActivitySummary{},
		Laps:               b.laps,
	}
	n := len(b.pts)
	if n == 0 {
		return Leg{Payload: payload}, nil
	}
	st := &cairnv1.ActivityStream{SampleCount: clampInt32(n), ResolutionHz: 1.0}
	st.TimeS = make([]float64, n)
	c := newColumns(n)
	c.rebase = b.rebaseDist
	for i, p := range b.pts {
		st.TimeS[i] = p.Time.Sub(start).Seconds()
		c.addGeo(b.pts, i)
		c.addSensors(p, i)
	}
	c.fillStream(st)
	payload.Summary = c.summary(n)
	return Leg{Payload: payload, Stream: st}, nil
}

func mkF(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	return out
}
func mkI(n int) []int32 { return make([]int32, n) }

// haversine returns the great-circle distance in metres.
func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return R * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

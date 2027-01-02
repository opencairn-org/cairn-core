package fileimport

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"sort"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

// ---------------------------------------------------------------------------
// TCX
//
// One leg per <Activity>. A <MultiSportSession> lists its activities under
// <FirstSport>/<NextSport>, each NextSport optionally preceded by a
// <Transition> (a lap without a sport), which becomes a transition leg.
// ---------------------------------------------------------------------------

type tcxFile struct {
	XMLName    xml.Name      `xml:"TrainingCenterDatabase"`
	Activities []tcxActivity `xml:"Activities>Activity"`
	MultiSport []struct {
		First struct {
			Activity *tcxActivity `xml:"Activity"`
		} `xml:"FirstSport"`
		Next []struct {
			Transition *tcxLap      `xml:"Transition"`
			Activity   *tcxActivity `xml:"Activity"`
		} `xml:"NextSport"`
	} `xml:"Activities>MultiSportSession"`
}

type tcxActivity struct {
	Sport string   `xml:"Sport,attr"`
	Lap   []tcxLap `xml:"Lap"`
}

type tcxLap struct {
	StartTime    string   `xml:"StartTime,attr"`
	TotalTimeS   float64  `xml:"TotalTimeSeconds"`
	DistanceM    *float64 `xml:"DistanceMeters"`
	AvgHeartRate *struct {
		Value int `xml:"Value"`
	} `xml:"AverageHeartRateBpm"`
	MaxHeartRate *struct {
		Value int `xml:"Value"`
	} `xml:"MaximumHeartRateBpm"`
	Cadence *int `xml:"Cadence"`
	Track   []struct {
		Pt []tcxPt `xml:"Trackpoint"`
	} `xml:"Track"`
	Ext struct {
		AvgSpeed *float64 `xml:"LX>AvgSpeed"`
		AvgWatts *int     `xml:"LX>AvgWatts"`
		MaxWatts *int     `xml:"LX>MaxWatts"`
	} `xml:"Extensions"`
}

type tcxPt struct {
	Time     string `xml:"Time"`
	Position *struct {
		Lat float64 `xml:"LatitudeDegrees"`
		Lon float64 `xml:"LongitudeDegrees"`
	} `xml:"Position"`
	Alt   *float64 `xml:"AltitudeMeters"`
	Dist  *float64 `xml:"DistanceMeters"`
	Cad   *int     `xml:"Cadence"`
	HRBpm *struct {
		Value int `xml:"Value"`
	} `xml:"HeartRateBpm"`
	Ext struct {
		Watts *int     `xml:"TPX>Watts"`
		Speed *float64 `xml:"TPX>Speed"`
	} `xml:"Extensions"`
}

func parseTCX(raw []byte) ([]Leg, error) {
	// Refuse an oversized file before decoding it whole into memory; a cheap
	// byte count of the trackpoint tag bounds the allocation xml.Unmarshal does.
	if bytes.Count(raw, []byte("<Trackpoint")) > MaxTrackPoints {
		return nil, ErrTooManyPoints
	}
	var x tcxFile
	if err := xml.Unmarshal(raw, &x); err != nil { //nolint:gosec // G709: encoding/xml resolves no external entities; decodes into a fixed struct
		return nil, fmt.Errorf("tcx: %w", err)
	}
	acts := tcxActivities(x)
	if len(acts) == 0 {
		return nil, fmt.Errorf("tcx: no activities")
	}
	if len(acts) == 1 {
		leg, err := tcxLeg(acts[0], false)
		if err != nil {
			return nil, err
		}
		return []Leg{leg}, nil
	}
	var legs []Leg
	for _, act := range acts {
		// An activity without duration says nothing.
		if leg, err := tcxLeg(act, true); err == nil {
			legs = append(legs, leg)
		}
	}
	if len(legs) == 0 {
		return nil, fmt.Errorf("tcx: no activity with a duration")
	}
	sort.SliceStable(legs, func(i, j int) bool {
		return legs[i].Payload.GetStartTime().AsTime().Before(legs[j].Payload.GetStartTime().AsTime())
	})
	return numberLegs(legs), nil
}

// tcxActivities lists the file's activities: the plain ones, then each
// multisport session's, a transition becoming an activity of its own.
func tcxActivities(x tcxFile) []tcxActivity {
	acts := append([]tcxActivity(nil), x.Activities...)
	for _, ms := range x.MultiSport {
		if ms.First.Activity != nil {
			acts = append(acts, *ms.First.Activity)
		}
		for _, next := range ms.Next {
			if next.Transition != nil {
				acts = append(acts, tcxActivity{Sport: "Transition", Lap: []tcxLap{*next.Transition}})
			}
			if next.Activity != nil {
				acts = append(acts, *next.Activity)
			}
		}
	}
	return acts
}

// tcxLeg builds one activity. In a multi-activity file the laps bound the leg
// (a transition may hold no track point at all) and the distance restarts.
func tcxLeg(act tcxActivity, multi bool) (Leg, error) {
	b := newActivityBuilder("", kindFromLabel(act.Sport))
	b.rebaseDist = multi
	var timer time.Duration
	for _, lap := range act.Lap {
		for _, track := range lap.Track {
			for _, p := range track.Pt {
				b.add(tcxSample(p))
			}
		}
		start, err := time.Parse(time.RFC3339, lap.StartTime)
		if err != nil {
			continue // a lap without a start cannot be placed
		}
		total := time.Duration(lap.TotalTimeS * float64(time.Second))
		timer += total
		b.laps = append(b.laps, tcxLapProto(lap, start, total, len(b.laps)+1))
		if multi {
			b.extend(start, start.Add(total))
		}
	}
	// TotalTimeSeconds is timer time: their sum is the moving time when every
	// lap could be placed.
	if len(b.laps) == len(act.Lap) {
		b.moving = timer
	}
	return b.finish()
}

func tcxSample(p tcxPt) samplePoint {
	t, _ := time.Parse(time.RFC3339, p.Time)
	sp := samplePoint{Time: t, Alt: p.Alt, Dist: p.Dist, Cad: p.Cad, Power: p.Ext.Watts, Speed: p.Ext.Speed}
	if p.Position != nil {
		sp.HasLatLon, sp.Lat, sp.Lon = true, p.Position.Lat, p.Position.Lon
	}
	if p.HRBpm != nil {
		hr := p.HRBpm.Value
		sp.HR = &hr
	}
	return sp
}

func tcxLapProto(l tcxLap, start time.Time, total time.Duration, index int) *cairnv1.ActivityLap {
	lap := &cairnv1.ActivityLap{
		Index:           clampInt32(index),
		StartTime:       timestamppb.New(start.UTC()),
		ElapsedDuration: durationpb.New(total),
		MovingDuration:  durationpb.New(total),
		DistanceM:       l.DistanceM,
		AvgSpeedMps:     l.Ext.AvgSpeed,
	}
	if lap.AvgSpeedMps == nil && l.DistanceM != nil && total > 0 {
		v := *l.DistanceM / total.Seconds()
		lap.AvgSpeedMps = &v
	}
	if l.AvgHeartRate != nil {
		lap.AvgHeartRateBpm = int32p(l.AvgHeartRate.Value)
	}
	if l.MaxHeartRate != nil {
		lap.MaxHeartRateBpm = int32p(l.MaxHeartRate.Value)
	}
	if l.Cadence != nil {
		lap.AvgCadence = int32p(*l.Cadence)
	}
	if l.Ext.AvgWatts != nil {
		lap.AvgPowerW = int32p(*l.Ext.AvgWatts)
	}
	if l.Ext.MaxWatts != nil {
		lap.MaxPowerW = int32p(*l.Ext.MaxWatts)
	}
	return lap
}

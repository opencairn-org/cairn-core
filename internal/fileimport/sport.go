package fileimport

import (
	"strings"

	"github.com/tormoder/fit"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
)

// sportKind is what a file says about the sport, mapped to cairn's
// classification. native keeps the file's own wording.
type sportKind struct {
	typ        cairnv1.ActivityType
	discipline cairnv1.Discipline
	ebike      bool
	virtual    bool
	native     string
}

func k(t cairnv1.ActivityType, d cairnv1.Discipline) sportKind {
	return sportKind{typ: t, discipline: d}
}

const noDiscipline = cairnv1.Discipline_DISCIPLINE_UNSPECIFIED

// The FIT sport and sub-sport tables mirror the provider SDK's fitmap, so an
// uploaded file and the same file fetched by a provider worker classify alike.
var (
	fitSports = map[fit.Sport]sportKind{
		fit.SportCycling:               k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, noDiscipline),
		fit.SportEBiking:               {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, ebike: true},
		fit.SportRunning:               k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, noDiscipline),
		fit.SportSwimming:              k(cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, noDiscipline),
		fit.SportHiking:                k(cairnv1.ActivityType_ACTIVITY_TYPE_HIKE, noDiscipline),
		fit.SportMountaineering:        k(cairnv1.ActivityType_ACTIVITY_TYPE_HIKE, noDiscipline),
		fit.SportSnowshoeing:           k(cairnv1.ActivityType_ACTIVITY_TYPE_HIKE, noDiscipline),
		fit.SportWalking:               k(cairnv1.ActivityType_ACTIVITY_TYPE_WALK, noDiscipline),
		fit.SportRowing:                k(cairnv1.ActivityType_ACTIVITY_TYPE_ROW, noDiscipline),
		fit.SportAlpineSkiing:          k(cairnv1.ActivityType_ACTIVITY_TYPE_SKI, cairnv1.Discipline_DISCIPLINE_SKI_ALPINE),
		fit.SportCrossCountrySkiing:    k(cairnv1.ActivityType_ACTIVITY_TYPE_SKI, cairnv1.Discipline_DISCIPLINE_SKI_NORDIC),
		fit.SportSnowboarding:          k(cairnv1.ActivityType_ACTIVITY_TYPE_SNOWBOARD, noDiscipline),
		fit.SportInlineSkating:         k(cairnv1.ActivityType_ACTIVITY_TYPE_SKATE, noDiscipline),
		fit.SportIceSkating:            k(cairnv1.ActivityType_ACTIVITY_TYPE_SKATE, noDiscipline),
		fit.SportKayaking:              k(cairnv1.ActivityType_ACTIVITY_TYPE_KAYAK, noDiscipline),
		fit.SportPaddling:              k(cairnv1.ActivityType_ACTIVITY_TYPE_KAYAK, noDiscipline),
		fit.SportRafting:               k(cairnv1.ActivityType_ACTIVITY_TYPE_KAYAK, noDiscipline),
		fit.SportStandUpPaddleboarding: k(cairnv1.ActivityType_ACTIVITY_TYPE_SUP, noDiscipline),
		fit.SportSurfing:               k(cairnv1.ActivityType_ACTIVITY_TYPE_SURF, noDiscipline),
		fit.SportWindsurfing:           k(cairnv1.ActivityType_ACTIVITY_TYPE_SURF, noDiscipline),
		fit.SportKitesurfing:           k(cairnv1.ActivityType_ACTIVITY_TYPE_SURF, noDiscipline),
		fit.SportWakesurfing:           k(cairnv1.ActivityType_ACTIVITY_TYPE_SURF, noDiscipline),
		fit.SportGolf:                  k(cairnv1.ActivityType_ACTIVITY_TYPE_GOLF, noDiscipline),
		fit.SportRockClimbing:          k(cairnv1.ActivityType_ACTIVITY_TYPE_CLIMB, noDiscipline),
		fit.SportTennis:                k(cairnv1.ActivityType_ACTIVITY_TYPE_TENNIS, noDiscipline),
		fit.SportRacket:                k(cairnv1.ActivityType_ACTIVITY_TYPE_TENNIS, noDiscipline),
		fit.SportTransition:            k(cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION, noDiscipline),
	}
	fitCyclingSubs = map[fit.SubSport]sportKind{
		fit.SubSportRoad:            k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_ROAD),
		fit.SubSportCommuting:       k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_ROAD),
		fit.SubSportRecumbent:       k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_ROAD),
		fit.SubSportMountain:        k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_MTB),
		fit.SubSportDownhill:        k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_MTB),
		fit.SubSportGravelCycling:   k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_GRAVEL),
		fit.SubSportMixedSurface:    k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_GRAVEL),
		fit.SubSportCyclocross:      k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_CYCLOCROSS),
		fit.SubSportTrackCycling:    k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_TRACK),
		fit.SubSportBmx:             k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_BMX),
		fit.SubSportIndoorCycling:   {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, discipline: cairnv1.Discipline_DISCIPLINE_RIDE_ROAD, virtual: true},
		fit.SubSportSpin:            {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, discipline: cairnv1.Discipline_DISCIPLINE_RIDE_ROAD, virtual: true},
		fit.SubSportVirtualActivity: {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, discipline: cairnv1.Discipline_DISCIPLINE_RIDE_ROAD, virtual: true},
		fit.SubSportEBikeFitness:    {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, discipline: cairnv1.Discipline_DISCIPLINE_RIDE_ROAD, ebike: true},
		fit.SubSportEBikeMountain:   {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, discipline: cairnv1.Discipline_DISCIPLINE_RIDE_MTB, ebike: true},
		fit.SubSportHandCycling:     k(cairnv1.ActivityType_ACTIVITY_TYPE_WHEELCHAIR, noDiscipline),
	}
	fitRunningSubs = map[fit.SubSport]sportKind{
		fit.SubSportStreet:          k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, cairnv1.Discipline_DISCIPLINE_RUN_ROAD),
		fit.SubSportTrail:           k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, cairnv1.Discipline_DISCIPLINE_RUN_TRAIL),
		fit.SubSportUltra:           k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, cairnv1.Discipline_DISCIPLINE_RUN_TRAIL),
		fit.SubSportTrack:           k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, cairnv1.Discipline_DISCIPLINE_RUN_TRACK),
		fit.SubSportTreadmill:       {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RUN, virtual: true},
		fit.SubSportIndoorRunning:   {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RUN, virtual: true},
		fit.SubSportVirtualActivity: {typ: cairnv1.ActivityType_ACTIVITY_TYPE_RUN, discipline: cairnv1.Discipline_DISCIPLINE_RUN_ROAD, virtual: true},
	}
	fitOtherSubs = map[fit.SubSport]sportKind{
		fit.SubSportLapSwimming: k(cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, cairnv1.Discipline_DISCIPLINE_SWIM_POOL),
		fit.SubSportOpenWater:   k(cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, cairnv1.Discipline_DISCIPLINE_SWIM_OPEN_WATER),
		fit.SubSportBackcountry: k(cairnv1.ActivityType_ACTIVITY_TYPE_SKI, cairnv1.Discipline_DISCIPLINE_SKI_BACKCOUNTRY),
		fit.SubSportSkateSkiing: k(cairnv1.ActivityType_ACTIVITY_TYPE_SKI, cairnv1.Discipline_DISCIPLINE_SKI_NORDIC),
		fit.SubSportElliptical:  k(cairnv1.ActivityType_ACTIVITY_TYPE_ELLIPTICAL, noDiscipline),
	}
)

// kindFromFIT classifies a FIT session.
func kindFromFIT(sport fit.Sport, sub fit.SubSport) sportKind {
	out := sportKind{typ: cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT}
	found := false
	switch sport { //nolint:exhaustive // only the sports with a sub-sport table
	case fit.SportCycling:
		out, found = lookupSub(fitCyclingSubs, sub)
	case fit.SportRunning:
		out, found = lookupSub(fitRunningSubs, sub)
	case fit.SportSwimming, fit.SportAlpineSkiing, fit.SportCrossCountrySkiing, fit.SportFitnessEquipment:
		out, found = lookupSub(fitOtherSubs, sub)
	}
	if !found {
		if v, ok := fitSports[sport]; ok {
			out = v
		} else {
			out = sportKind{typ: cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT}
		}
	}
	out.native = sport.String()
	return out
}

func lookupSub(table map[fit.SubSport]sportKind, sub fit.SubSport) (sportKind, bool) {
	v, ok := table[sub]
	return v, ok
}

// labelKinds maps a free-text sport label (GPX <type>, TCX Sport=) by
// substring, first match wins; the order keeps "wheelchair push walk" from
// reading as a walk and "snowboard" from reading as anything else.
var labelKinds = []struct {
	needles []string
	kind    sportKind
}{
	{[]string{"transition"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION, noDiscipline)},
	{[]string{"wheelchair", "handcycl"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_WHEELCHAIR, noDiscipline)},
	{[]string{"cycl", "ride", "bike", "biking"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_RIDE, cairnv1.Discipline_DISCIPLINE_RIDE_ROAD)},
	{[]string{"run"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_RUN, cairnv1.Discipline_DISCIPLINE_RUN_ROAD)},
	{[]string{"hik", "mountaineer", "snowshoe"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_HIKE, noDiscipline)},
	{[]string{"walk"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_WALK, noDiscipline)},
	{[]string{"swim"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SWIM, noDiscipline)},
	{[]string{"snowboard"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SNOWBOARD, noDiscipline)},
	{[]string{"paddleboard", "sup"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SUP, noDiscipline)},
	{[]string{"surf"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SURF, noDiscipline)},
	{[]string{"kayak", "canoe", "paddl", "raft"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_KAYAK, noDiscipline)},
	{[]string{"row"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_ROW, noDiscipline)},
	{[]string{"ski"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SKI, noDiscipline)},
	{[]string{"skat"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_SKATE, noDiscipline)},
	{[]string{"golf"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_GOLF, noDiscipline)},
	{[]string{"climb", "boulder"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_CLIMB, noDiscipline)},
	{[]string{"tennis", "squash", "badminton", "padel", "racket"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_TENNIS, noDiscipline)},
	{[]string{"elliptical"}, k(cairnv1.ActivityType_ACTIVITY_TYPE_ELLIPTICAL, noDiscipline)},
}

// kindFromLabel classifies a free-text sport label; unknown labels are a workout.
func kindFromLabel(label string) sportKind {
	s := strings.ToLower(label)
	for _, entry := range labelKinds {
		for _, needle := range entry.needles {
			if strings.Contains(s, needle) {
				out := entry.kind
				out.native = label
				return out
			}
		}
	}
	return sportKind{typ: cairnv1.ActivityType_ACTIVITY_TYPE_WORKOUT, native: label}
}

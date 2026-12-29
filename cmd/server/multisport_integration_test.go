//go:build integration

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tormoder/fit"

	"github.com/opencairn-org/cairn-core/internal/domain"
)

// fitTriathlon is a swim (10 min), a transition (1 min, no samples) and a ride
// (20 min) in one FIT file, each with one lap.
func fitTriathlon(t *testing.T, start time.Time) []byte {
	t.Helper()
	f, err := fit.NewFile(fit.FileTypeActivity, fit.NewHeader(fit.V20, true))
	if err != nil {
		t.Fatal(err)
	}
	f.FileId.Type = fit.FileTypeActivity
	f.FileId.Manufacturer = fit.ManufacturerDevelopment
	f.FileId.TimeCreated = start
	act, err := f.Activity()
	if err != nil {
		t.Fatal(err)
	}
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	leg := func(from, to int, sport fit.Sport, records bool) {
		if records {
			for s := from; s <= to; s += 5 {
				r := fit.NewRecordMsg()
				r.Timestamp = at(s)
				r.PositionLat = fit.NewLatitudeDegrees(47 + float64(s)*0.00003)
				r.PositionLong = fit.NewLongitudeDegrees(8 + float64(s)*0.00002)
				r.Distance = uint32(s * 4 * 100) //nolint:gosec // test data
				r.HeartRate = 140
				act.Records = append(act.Records, r)
			}
		}
		ses := fit.NewSessionMsg()
		ses.StartTime, ses.Timestamp, ses.Sport = at(from), at(to), sport
		ses.TotalElapsedTime = uint32((to - from) * 1000) //nolint:gosec // test data
		ses.TotalTimerTime = ses.TotalElapsedTime
		act.Sessions = append(act.Sessions, ses)
		lap := fit.NewLapMsg()
		lap.StartTime, lap.Timestamp = at(from), at(to)
		lap.TotalElapsedTime, lap.TotalTimerTime = ses.TotalElapsedTime, ses.TotalElapsedTime
		act.Laps = append(act.Laps, lap)
	}
	leg(0, 600, fit.SportSwimming, true)
	leg(600, 660, fit.SportTransition, false)
	leg(660, 1860, fit.SportCycling, true)
	am := fit.NewActivityMsg()
	am.Timestamp = at(1860)
	am.NumSessions = 3
	am.Event, am.EventType = fit.EventActivity, fit.EventTypeStop
	act.Activity = am
	var buf bytes.Buffer
	if err := fit.Encode(&buf, f, binary.LittleEndian); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func strs(m map[string]any, k string) []string {
	raw, _ := m[k].([]any)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

// A multisport file becomes one activity per leg, linked as a group; the
// transition shows only inside the group; the upload is idempotent and
// scoped to the uploading user.
func TestAPI_MultisportUpload(t *testing.T) {
	env := newITestEnv(t)
	erin := env.user("iterin", domain.UserRoleUser)
	start := time.Now().UTC().Add(-96 * time.Hour).Truncate(time.Second)
	raw := fitTriathlon(t, start)

	up := erin.upload("tri.fit", raw)
	ids := strs(up, "activity_ids")
	if len(ids) != 3 || ids[0] != str(up, "activity_id") {
		t.Fatalf("upload returned %v (activity_id %s)", ids, str(up, "activity_id"))
	}

	var legs struct {
		Legs []struct {
			ID       string `json:"id"`
			LegIndex int    `json:"leg_index"`
			Type     string `json:"type"`
			Elapsed  int    `json:"elapsed_duration_s"`
			Current  bool   `json:"current"`
			// On every leg (the event page reads them); null or empty when unknown.
			Discipline *string `json:"discipline"`
			Elevation  any     `json:"elevation_gain_m"`
		} `json:"legs"`
	}
	if err := json.Unmarshal(erin.do(http.MethodGet, "/api/activities/"+ids[2]+"/legs", nil, http.StatusOK), &legs); err != nil {
		t.Fatal(err)
	}
	if len(legs.Legs) != 3 {
		t.Fatalf("%d legs, want 3", len(legs.Legs))
	}
	for i, want := range []struct {
		typ     string
		elapsed int
	}{{"swim", 600}, {"transition", 60}, {"ride", 1200}} {
		l := legs.Legs[i]
		if l.ID != ids[i] || l.LegIndex != i+1 || l.Type != want.typ || l.Elapsed != want.elapsed || l.Current != (i == 2) {
			t.Errorf("leg %d: %+v", i+1, l)
		}
		if l.Discipline == nil {
			t.Errorf("leg %d has no discipline field", i+1)
		}
	}

	// The Connect read returns the same legs, with the link on each.
	rpc := erin.post("/cairn.v1.ActivityService/ListMultisportLegs", map[string]any{"activityId": ids[0]}, http.StatusOK)
	rpcLegs, _ := rpc["legs"].([]any)
	if len(rpcLegs) != 3 {
		t.Fatalf("ListMultisportLegs: %d legs", len(rpcLegs))
	}
	ms, _ := rpcLegs[1].(map[string]any)["multisport"].(map[string]any)
	if ms["legIndex"] != float64(2) || ms["legCount"] != float64(3) || ms["group"] == "" {
		t.Errorf("leg 2 link: %v", ms)
	}

	// Lists show the two sport legs, never the transition.
	var feed struct {
		Activities []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Leg  int    `json:"multisport_leg"`
			Legs int    `json:"multisport_legs"`
		} `json:"activities"`
	}
	if err := json.Unmarshal(erin.do(http.MethodGet, "/api/activities/feed", nil, http.StatusOK), &feed); err != nil {
		t.Fatal(err)
	}
	if len(feed.Activities) != 2 {
		t.Fatalf("feed lists %d activities, want 2: %+v", len(feed.Activities), feed.Activities)
	}
	for _, a := range feed.Activities {
		if a.Type == "transition" || a.Legs != 3 || a.Leg == 0 {
			t.Errorf("feed entry %+v", a)
		}
	}
	// The ride keeps its lap and starts its distance at zero.
	var laps struct {
		Laps []map[string]any `json:"laps"`
	}
	if err := json.Unmarshal(erin.do(http.MethodGet, "/api/activities/"+ids[2]+"/laps", nil, http.StatusOK), &laps); err != nil || len(laps.Laps) != 1 {
		t.Fatalf("ride laps: %v %v", laps.Laps, err)
	}

	// The same bytes again refresh the same three activities.
	again := erin.upload("tri.fit", raw)
	if got := strs(again, "activity_ids"); len(got) != 3 || got[0] != ids[0] || got[1] != ids[1] || got[2] != ids[2] {
		t.Fatalf("re-upload returned %v, want %v", got, ids)
	}
	// Another user uploading the file gets activities of their own.
	frank := env.user("itfrank", domain.UserRoleUser)
	theirs := strs(frank.upload("tri.fit", raw), "activity_ids")
	if len(theirs) != 3 || theirs[0] == ids[0] {
		t.Fatalf("second user's upload returned %v (first user's: %v)", theirs, ids)
	}
	frank.do(http.MethodGet, "/api/activities/"+ids[0]+"/legs", nil, http.StatusNotFound)
}

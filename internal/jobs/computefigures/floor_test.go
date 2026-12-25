package computefigures

import (
	"fmt"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

const badInputTag = 5

// floorDay is how iv_history stores a day that holds the placeholder of IBKR: no value, reason bad_input.
func floorDay(day contracts.Day) contracts.ReadingRecord {
	code := badInputTag
	return contracts.ReadingRecord{Name: ibkrName, SubjectKind: "underlying", Subject: "SPY", Day: dateOf(day),
		State: "missing_input", ReasonCode: &code, Version: 1, Rev: 1}
}

func wantMissing(t *testing.T, f *fx, name string, code int) {
	t.Helper()
	r := reading(t, f, name, "underlying", "SPY")
	if r.State != "missing_input" || r.Value != nil || r.ReasonCode == nil || *r.ReasonCode != code {
		t.Errorf("%s = %+v, want missing with reason %d", name, r, code)
	}
}

// The rank and the percentile are over the newest 252 days that hold a value; the placeholder days between them
// are not among them.
func TestIvStatsSkipFloorDays(t *testing.T) {
	t.Parallel()
	f := world()
	for k, n := 1, 0; n < 252; k++ {
		if k%30 == 0 {
			f.readings = append(f.readings, floorDay(shiftDay(dayD, -k)))
			continue
		}
		n++ // the n-th value before the day holds 0.100 + n/1000
		v := fmt.Sprintf("%.6f", 0.1+float64(n)/1000)
		f.readings = append(f.readings, contracts.ReadingRecord{Name: ibkrName, SubjectKind: "underlying", Subject: "SPY",
			Day: dateOf(shiftDay(dayD, -k)), State: "ok", Value: &v, Rev: 1})
	}
	today := "0.2255"
	f.readings = append(f.readings, contracts.ReadingRecord{Name: ibkrName, SubjectKind: "underlying", Subject: "SPY",
		Day: dateOf(dayD), State: "ok", Value: &today, Rev: 1})
	runKeys(t, newJob(t, f, realFigs()), ivpIbkr, ivrIbkr)
	// 125 of the values 0.101 .. 0.352 are at or below 0.2255; the rank is (0.2255-0.101)/(0.352-0.101).
	for name, want := range map[string]string{ivpIbkr: "0.496032", ivrIbkr: "0.496016"} {
		r := reading(t, f, name, "underlying", "SPY")
		if r.State != "ok" || r.Value == nil || *r.Value != want {
			t.Errorf("%s = %+v, want ok %s", name, r, want)
		}
	}
}

// A day that holds the placeholder leaves the three figures missing for that reason.
func TestFloorTodayLeavesFiguresMissing(t *testing.T) {
	t.Parallel()
	// covers: A5
	f, b := world(), &fakeBars{}
	b.addCloses("trades", dayD, alternating(160))
	addIv(f, ibkrName, 252, "")
	f.readings = append(f.readings, floorDay(dayD))
	runAll(t, hvJob(t, f, b, realFigs()))
	for _, name := range []string{ivpIbkr, ivrIbkr, "market.vol_edge"} {
		wantMissing(t, f, name, badInputTag)
	}
}

// The correction of a stored figure is a newer version of it; a recompute writes over that one, not under it.
func TestRecomputeWritesTheNewestVersionOfAFigure(t *testing.T) {
	t.Parallel()
	f := world()
	addIv(f, ibkrName, 252, "0.2255")
	code := badInputTag
	f.readings = append(f.readings, contracts.ReadingRecord{Name: ivrIbkr, SubjectKind: "underlying", Subject: "SPY",
		Day: dateOf(dayD), State: "missing_input", ReasonCode: &code, Version: 2, Rev: 2})
	runKeys(t, newJob(t, f, realFigs()), ivrIbkr)
	r := reading(t, f, ivrIbkr, "underlying", "SPY")
	if r.State != "ok" || r.Version != 2 || r.Rev != 3 {
		t.Fatalf("ivr_ibkr %+v, want ok at version 2 rev 3", r)
	}
}

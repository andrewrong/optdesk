package computefigures

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const ivName = "market.ivr_ibkr"

// The old days are sessions before the day the reconciler runs.
const (
	legacyDay = contracts.Day("2026-11-30")
	todayDay  = contracts.Day("2026-12-07")
)

// legacyHarness is the reconciler over a world whose SPY and QQQ have a stored IBKR IV series on every calendar day
// from 2026-03-01 to todayDay, with sessions on days, and the clock at the slot of todayDay.
func legacyHarness(t *testing.T, days ...contracts.Day) (*fx, *recHarness) {
	t.Helper()
	f := world()
	f.sessions = nil
	all := append([]contracts.Day{todayDay}, days...)
	for _, d := range all {
		tm, _ := parseDay(d)
		f.addSession(d, true, tm.Add(14*time.Hour+30*time.Minute), tm.Add(21*time.Hour))
	}
	for i, d := 0, contracts.Day("2026-03-01"); d <= todayDay; i, d = i+1, shiftDay(d, 1) {
		for _, subj := range []string{"SPY", "QQQ"} {
			f.readings = append(f.readings, contracts.ReadingRecord{Name: ibkrName, SubjectKind: kindUnderlying, Subject: subj,
				Day: dateOf(d), State: "ok", Value: new(fmt.Sprintf("%.6f", 0.1+float64(i)/1000)), Rev: 1})
		}
	}
	h := newRecHarnessAt(t, f.stores(), sessionOf(todayDay).CloseAt.Add(30*time.Minute), all...)
	return f, h
}

// addLegacy stores the reading as an older run left it: missing_input at rev 1.
func addLegacy(f *fx, name, kind, subj string, day contracts.Day) {
	r, _ := newFigs().rules.Rule(name)
	f.readings = append(f.readings, contracts.ReadingRecord{Name: name, Version: r.Version, SubjectKind: kind, Subject: subj,
		Day: dateOf(day), State: "missing_input", ReasonCode: new(1), Rev: 1, Origin: "compute_figures", Cutoff: slotName})
}

// addStillMissing stores a missing_input reading of SPY as the job itself would store it for a day whose IBKR value
// is not in: the same rows hash, so a run of the key again changes nothing. The IBKR value of that day is removed.
func addStillMissing(f *fx, name string, day contracts.Day) {
	f.readings = slices.DeleteFunc(f.readings, func(r contracts.ReadingRecord) bool { return r.Name == ibkrName && dayOf(r.Day) == day })
	rows, _ := f.LatestReadings(context.Background(), ibkrName, kindUnderlying, "SPY", shiftDay(day, -518), day)
	var lines []string
	for _, r := range rows {
		lines = append(lines, string(dayOf(r.Day))+"|"+*r.Value)
	}
	addLegacy(f, name, kindUnderlying, "SPY", day)
	// the job's hash: the newest window of values and today, the input key, why today has none, and the rule
	rule, _ := newFigs().rules.Rule(name)
	lines = append(lines[len(lines)-rule.Window-1:], "input|"+ibkrName+"|"+kindUnderlying+"|SPY", "today|"+string(compute.NoInput))
	j := &job{rule: map[string]compute.Rule{name: rule}}
	f.readings[len(f.readings)-1].RowsSha256 = j.inputHash(lines, name)
}

func newestOf(t *testing.T, f *fx, name, kind, subj string, day contracts.Day) contracts.ReadingRecord {
	t.Helper()
	rows, _ := f.LatestReadings(context.Background(), name, kind, subj, day, day)
	if len(rows) != 1 {
		t.Fatalf("%s|%s|%s on %s: %d readings, want 1", name, kind, subj, day, len(rows))
	}
	return rows[0]
}

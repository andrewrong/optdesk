package computefigures

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

const ivName = "market.ivr_ibkr"

// MissingReadings lists the newest rev of every missing_input reading from since on, whatever its name and subject.
func (f *fx) MissingReadings(_ context.Context, since contracts.Day) ([]readingkey.MissingKey, error) {
	type k struct {
		name, kind, subj string
		day              contracts.Day
	}
	newest := map[k]contracts.ReadingRecord{}
	for _, r := range f.readings {
		key := k{r.Name, r.SubjectKind, r.Subject, dayOf(r.Day)}
		if old, ok := newest[key]; !ok || r.Rev > old.Rev {
			newest[key] = r
		}
	}
	var out []readingkey.MissingKey
	for key, r := range newest {
		if r.State == "missing_input" && key.day >= since {
			out = append(out, readingkey.MissingKey{Name: key.name, SubjectKind: key.kind, Subject: key.subj, Day: key.day, Rev: r.Rev})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		return out[i].Name+out[i].Subject < out[j].Name+out[j].Subject
	})
	return out, nil
}

// legacyDays: the legacy days sit between the default since day (2026-11-27) and the day the reconciler runs.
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

// addLegacy stores the reading as the build before the fix left it: missing_input at rev 1.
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
	f.readings[len(f.readings)-1].RowsSha256 = hashLines(lines)
}

func newestOf(t *testing.T, f *fx, name, kind, subj string, day contracts.Day) contracts.ReadingRecord {
	t.Helper()
	rows, _ := f.LatestReadings(context.Background(), name, kind, subj, day, day)
	if len(rows) != 1 {
		t.Fatalf("%s|%s|%s on %s: %d readings, want 1", name, kind, subj, day, len(rows))
	}
	return rows[0]
}

func TestLegacyMissingInputRecomputedThroughReconciler(t *testing.T) {
	t.Parallel()
	// covers: A1
	f, h := legacyHarness(t, legacyDay)
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay)
	h.reconcile(t, todayDay)
	got := newestOf(t, f, ivName, kindUnderlying, "SPY", legacyDay)
	if got.State != "ok" || got.Rev != 2 {
		t.Fatalf("legacy reading after the reconciler ran: %+v, want ok at rev 2", got)
	}
}

// rowsOf counts the stored revs of one reading.
func rowsOf(f *fx, name, subj string, day contracts.Day) int {
	n := 0
	for _, r := range f.readings {
		if r.Name == name && r.Subject == subj && dayOf(r.Day) == day {
			n++
		}
	}
	return n
}

func TestLegacyMissingScanSecondRunRecomputesNothing(t *testing.T) {
	t.Parallel()
	// covers: A2
	f, h := legacyHarness(t, legacyDay)
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay)
	h.reconcile(t, todayDay)
	// a restart: a new job and a new ledger over the same database run the day again
	again := newRecHarnessAt(t, f.stores(), h.clk.Now(), legacyDay, todayDay)
	again.reconcile(t, todayDay)
	if n := rowsOf(f, ivName, "SPY", legacyDay); n != 2 {
		t.Fatalf("%d revs of the legacy reading, want 2 (the legacy row and one recompute)", n)
	}
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", legacyDay); got.Rev != 2 || got.State != "ok" {
		t.Fatalf("legacy reading after the second run: %+v, want ok still at rev 2", got)
	}
}

func TestLegacyMissingScanLeavesReadingWithoutInput(t *testing.T) {
	t.Parallel()
	noRows := contracts.Day("2026-12-02") // the IBKR value of this day never arrived
	f, h := legacyHarness(t, legacyDay)
	addStillMissing(f, ivName, noRows)
	h.reconcile(t, todayDay)
	got := newestOf(t, f, ivName, kindUnderlying, "SPY", noRows)
	if got.State != "missing_input" || got.Rev != 1 || rowsOf(f, ivName, "SPY", noRows) != 1 {
		t.Fatalf("reading whose input is still absent: %+v (%d revs), want the legacy row alone at rev 1", got, rowsOf(f, ivName, "SPY", noRows))
	}
	if runs := h.led.runsOf(noRows, keyOf(ivName, kindUnderlying, "SPY")); len(runs) != 0 {
		t.Fatalf("%d reconciler runs of the left reading, want none (no retry)", len(runs))
	}
}

func TestLegacyMissingScanHonorsSinceDay(t *testing.T) {
	t.Parallel()
	before := contracts.Day("2026-11-26") // the day before the default since day, 2026-11-27
	f, h := legacyHarness(t, legacyDay)
	addLegacy(f, ivName, kindUnderlying, "SPY", before)
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay)
	h.reconcile(t, todayDay)
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", before); got.Rev != 1 || got.State != "missing_input" {
		t.Fatalf("reading before the since day: %+v, want it untouched at rev 1", got)
	}
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", legacyDay); got.Rev != 2 || got.State != "ok" {
		t.Fatalf("reading after the since day: %+v, want ok at rev 2", got)
	}
}

func TestLegacyMissingScanCoversEveryReadingName(t *testing.T) {
	t.Parallel()
	f, h := legacyHarness(t, legacyDay)
	addLegacy(f, ivName, kindUnderlying, "QQQ", legacyDay)  // an underlying that is no index
	addLegacy(f, ivpIbkr, kindUnderlying, "QQQ", legacyDay) // another figure name on it
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay)
	h.reconcile(t, todayDay)
	for _, subj := range []string{"QQQ", "SPY"} {
		if got := newestOf(t, f, ivName, kindUnderlying, subj, legacyDay); got.Rev != 2 || got.State != "ok" {
			t.Fatalf("iv30 of %s: %+v, want ok at rev 2", subj, got)
		}
	}
	if got := newestOf(t, f, ivpIbkr, kindUnderlying, "QQQ", legacyDay); got.Rev < 2 {
		t.Fatalf("ivp of QQQ: %+v, want it selected and run again (a new rev)", got)
	}
}

// scanLogs are the attributes of the scan's log lines written while fn runs. Not parallel: it swaps the default logger.
func scanLogs(t *testing.T, fn func()) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	fn()
	slog.SetDefault(old)
	var out []map[string]any
	for line := range bytes.SplitSeq(buf.Bytes(), []byte("\n")) {
		var m map[string]any
		if json.Unmarshal(line, &m) == nil && m["msg"] == "computefigures: legacy missing_input scan" {
			out = append(out, m)
		}
	}
	return out
}

func TestLegacyMissingScanLogsCountsAndDayRange(t *testing.T) {
	// covers: A6
	noRows := contracts.Day("2026-12-02")
	f, h := legacyHarness(t, legacyDay)
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay) // recomputed
	addLegacy(f, ivName, kindUnderlying, "QQQ", legacyDay) // recomputed
	addStillMissing(f, ivName, noRows)                     // left: its IBKR value is not in
	logs := scanLogs(t, func() { h.reconcile(t, todayDay) })
	if len(logs) != 1 {
		t.Fatalf("%d scan log lines, want 1: %v", len(logs), logs)
	}
	want := map[string]any{"since": "2026-11-27", "selected": 3.0, "recomputed": 2.0, "left": 1.0,
		"earliest": "2026-11-30", "latest": "2026-12-02"}
	for k, v := range want {
		if logs[0][k] != v {
			t.Fatalf("log field %s = %v, want %v (line %v)", k, logs[0][k], v, logs[0])
		}
	}

	_, empty := legacyHarness(t, legacyDay)
	logs = scanLogs(t, func() { empty.reconcile(t, todayDay) })
	if len(logs) != 1 || logs[0]["selected"] != 0.0 || logs[0]["recomputed"] != 0.0 || logs[0]["left"] != 0.0 {
		t.Fatalf("scan log without legacy readings: %v, want one line with zero counts", logs)
	}
}

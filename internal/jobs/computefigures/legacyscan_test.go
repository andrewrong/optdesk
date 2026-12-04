package computefigures

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

const ivName = "market.iv30_own"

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

// legacyHarness is the reconciler over a world whose SPY has option rows on days, the rate of each of days
// stored (the input that "arrived since"), and the clock at the slot of todayDay.
func legacyHarness(t *testing.T, days ...contracts.Day) (*fx, *recHarness) {
	t.Helper()
	f := world()
	f.sessions = nil
	at := closeD.Add(time.Minute)
	// two expiries around thirty days from the legacy days, so IV30 is a value
	for i, exp := range []contracts.Day{"2026-12-24", "2027-01-29"} {
		tm, _ := parseDay(exp)
		f.addSession(exp, true, tm.Add(14*time.Hour+30*time.Minute), tm.Add(21*time.Hour))
		f.addOption(200+2*i, "C", "500", exp, eodRow(200+2*i, new(float64(9)), new(float64(11)), new(0.21), at))
		f.addOption(201+2*i, "P", "500", exp, eodRow(201+2*i, new(float64(8)), new(float64(10)), new(0.19), at))
	}
	base := f.eod[1]
	f.eod[1] = nil
	all := append([]contracts.Day{todayDay}, days...)
	for _, d := range all {
		tm, _ := parseDay(d)
		f.addSession(d, true, tm.Add(14*time.Hour+30*time.Minute), tm.Add(21*time.Hour))
		for _, row := range base {
			row.SessionDay = dateOf(d)
			f.eod[1] = append(f.eod[1], row)
		}
	}
	f.names[2] = "QQQ"
	f.latest = append(f.latest, store.OptionEodLatest{UnderlyingID: 2, SessionDay: dayD})
	for _, row := range slices.Clone(f.eod[1]) { // QQQ has the same chains under instrument ids of its own
		row.InstrumentID += 1000
		row.UnderlyingID = 2
		f.eod[2] = append(f.eod[2], row)
		tm := f.terms[int64(row.InstrumentID-1000)]
		tm.InstrumentID = int64(row.InstrumentID)
		f.terms[tm.InstrumentID] = tm
	}
	for _, d := range days {
		f.addRate(d, 4)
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
	noRows := contracts.Day("2026-12-02") // the option rows of this day never arrived
	f, h := legacyHarness(t, legacyDay, noRows)
	for _, id := range []int64{1, 2} {
		f.eod[id] = slices.DeleteFunc(f.eod[id], func(r contracts.OptionEod) bool { return dayOf(r.SessionDay) == noRows })
	}
	addLegacy(f, ivName, kindUnderlying, "SPY", noRows)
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
	f, h := legacyHarness(t, before, legacyDay)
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
	addLegacy(f, ivName, kindUnderlying, "QQQ", legacyDay) // an underlying that is no index
	addLegacy(f, ivpOwn, kindUnderlying, "QQQ", legacyDay) // another figure name on it
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay)
	h.reconcile(t, todayDay)
	for _, subj := range []string{"QQQ", "SPY"} {
		if got := newestOf(t, f, ivName, kindUnderlying, subj, legacyDay); got.Rev != 2 || got.State != "ok" {
			t.Fatalf("iv30 of %s: %+v, want ok at rev 2", subj, got)
		}
	}
	if got := newestOf(t, f, ivpOwn, kindUnderlying, "QQQ", legacyDay); got.Rev < 2 {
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
	f, h := legacyHarness(t, legacyDay, noRows)
	for _, id := range []int64{1, 2} {
		f.eod[id] = slices.DeleteFunc(f.eod[id], func(r contracts.OptionEod) bool { return dayOf(r.SessionDay) == noRows })
	}
	addLegacy(f, ivName, kindUnderlying, "SPY", legacyDay) // recomputed
	addLegacy(f, ivName, kindUnderlying, "QQQ", legacyDay) // recomputed
	addLegacy(f, ivName, kindUnderlying, "SPY", noRows)    // left: its option rows are not in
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

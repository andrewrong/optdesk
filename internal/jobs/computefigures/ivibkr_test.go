package computefigures

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	ivrIbkr = "market.ivr_ibkr"
	ivrOwn  = "market.ivr_own"
	iv30Own = "market.iv30_own"
	ivpOwn  = "market.ivp_own"
)

// addIvOf stores `prior` ok readings of market.iv_ibkr for subject (prior day k holds 0.100 + k/1000) and
// a reading of today when today is not empty.
func addIvOf(f *fx, subject string, prior int, today string) {
	row := func(d contracts.Day, v string) contracts.ReadingRecord {
		return contracts.ReadingRecord{Name: ibkrName, SubjectKind: "underlying", Subject: subject,
			Day: dateOf(d), State: "ok", Value: new(v), Rev: 1}
	}
	for k := 1; k <= prior; k++ {
		f.readings = append(f.readings, row(shiftDay(dayD, -k), fmt.Sprintf("%.6f", 0.1+float64(k)/1000)))
	}
	if today != "" {
		f.readings = append(f.readings, row(dayD, today))
	}
}

// covers: A1
func TestIvStatsRankFromIbkr(t *testing.T) {
	t.Parallel()
	f := world()
	addIv(f, ibkrName, 252, "0.2255") // prior values 0.101 .. 0.352
	runKeys(t, newJob(t, f, realFigs()), ivrIbkr, ivpIbkr)
	// (0.2255 - 0.101) / (0.352 - 0.101) = 0.496016; 125 of the 252 values are at or below 0.2255.
	if r := reading(t, f, ivrIbkr, "underlying", "SPY"); r.State != "ok" || r.Value == nil || *r.Value != "0.496016" {
		t.Fatalf("ivr_ibkr %+v, want ok 0.496016", r)
	}
	if r := reading(t, f, ivpIbkr, "underlying", "SPY"); r.State != "ok" || r.Value == nil || *r.Value != "0.496032" {
		t.Fatalf("ivp_ibkr %+v, want ok 0.496032", r)
	}
}

// covers: A2
func TestNoOwnIvReadings(t *testing.T) {
	t.Parallel()
	f := world()
	addIv(f, ibkrName, 252, "0.2255")
	j := newJob(t, f, realFigs())
	for _, k := range plan(t, j) {
		if slices.ContainsFunc([]string{iv30Own, ivrOwn, ivpOwn}, func(n string) bool { return strings.HasPrefix(k.SubjectKey, n+"|") }) {
			t.Fatalf("plan has the own key %s", k.SubjectKey)
		}
	}
	runAll(t, j)
	for _, r := range f.readings {
		if r.Name == iv30Own || r.Name == ivrOwn || r.Name == ivpOwn {
			t.Fatalf("stored %s of %s: the own IV readings are no longer written", r.Name, r.Subject)
		}
	}
}

// covers: A3
func TestIvStatsDoesNotKeepOwnSourceValue(t *testing.T) {
	t.Parallel()
	f := world()
	addIv(f, iv30Own, 252, "0.2255") // a full own series, and no IBKR reading of the day
	addIv(f, ibkrName, 252, "")
	runKeys(t, newJob(t, f, realFigs()), ivrIbkr, ivpIbkr)
	for _, n := range []string{ivrIbkr, ivpIbkr} {
		r := reading(t, f, n, "underlying", "SPY")
		if r.State != "missing_input" || r.Value != nil || r.ReasonCode == nil || *r.ReasonCode != 1 {
			t.Fatalf("%s %+v, want missing no_input with no value", n, r)
		}
	}
}

// covers: A7
func TestComputeFiguresAfterIvHistory(t *testing.T) {
	t.Parallel()
	d, ok := newJob(t, world(), newFigs()).(interface{ After() []string })
	if !ok {
		t.Fatal("compute_figures has no After")
	}
	if got := d.After(); !slices.Contains(got, "iv_history") {
		t.Fatalf("After() = %v, want iv_history among them", got)
	}
}

// covers: A8
func TestIvStatsCoversIndexSubjects(t *testing.T) {
	t.Parallel()
	f := world()
	addIvOf(f, "SPX", 252, "0.2255") // SPX has no option_eod row in this world
	j := newJob(t, f, realFigs())
	for _, n := range []string{ivrIbkr, ivpIbkr} {
		want := n + "|underlying|SPX"
		if !slices.ContainsFunc(plan(t, j), func(k contracts.ExpectedKey) bool { return k.SubjectKey == want }) {
			t.Fatalf("plan lacks %s", want)
		}
	}
	runAll(t, j)
	if r := reading(t, f, ivrIbkr, "underlying", "SPX"); r.State != "ok" || r.Value == nil || *r.Value != "0.496016" {
		t.Fatalf("ivr_ibkr of SPX %+v, want ok 0.496016", r)
	}
	if r := reading(t, f, ivpIbkr, "underlying", "SPX"); r.State != "ok" || r.Value == nil || *r.Value != "0.496032" {
		t.Fatalf("ivp_ibkr of SPX %+v, want ok 0.496032", r)
	}
}

package computefigures

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/ease"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const vixRatio = "market.vix_term_ratio"

// marks is the ledger's marks, by day.
type marks map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus

func (m marks) Present(_ context.Context, day contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	return m[day], nil
}

var vxv = contracts.ExpectedKey{DatasetID: "obs.series_point", SubjectKey: "VXVCLS"}

func ratioRun(j contracts.Job) contracts.JobResult {
	return j.Run(context.Background(), dayD, []contracts.ExpectedKey{keyOf(vixRatio, kindMarket, "VIXCLS")})
}

func TestMissingRequiredInputWaits(t *testing.T) {
	// covers: A4
	t.Parallel()
	f := world()
	f.addPoint("VIXCLS", dayD, 20)
	figs := counting(realFigs())
	j := gateJob(t, f, &fakeBars{}, figs, rules.New())
	for pass := range 2 {
		clear(figs.calls)
		wrote := f.inserts
		res := ratioRun(j)
		var waits contracts.MissingInputError
		if res.Err == nil || res.Err.Kind() != contracts.Retryable || !errors.As(res.Err, &waits) || !waits.MissingInput() {
			t.Fatalf("pass %d: error %v, want a retryable missing input", pass, res.Err)
		}
		if !strings.Contains(res.Err.Error(), "waiting on obs.series_point|VXVCLS") {
			t.Fatalf("pass %d: %q does not name the input it waits for", pass, res.Err)
		}
		if pass == 1 && (figs.total() != 0 || f.inserts != wrote) {
			t.Fatalf("unchanged inputs: compute calls %v, %d new readings", figs.calls, f.inserts-wrote)
		}
	}
}

func TestConfirmedMissingInputSettles(t *testing.T) {
	// covers: A5
	t.Parallel()
	settled := func(t *testing.T, res contracts.JobResult, input string) {
		t.Helper()
		if res.Err == nil || res.Err.Kind() != contracts.NoValue || !strings.Contains(res.Err.Error(), input) {
			t.Fatalf("error %v, want no_value naming %s", res.Err, input)
		}
	}
	t.Run("absent or given up", func(t *testing.T) {
		t.Parallel()
		f := world()
		f.addPoint("VIXCLS", dayD, 20)
		m := marks{}
		figs := counting(realFigs())
		st := f.stores()
		st.PriceBars, st.IndexIDs, st.Marks = &fakeBars{}, newIndexes(), m
		j := jobOf(t, st, figs)
		ratioRun(j) // waits: not marked yet
		m[dayD] = map[contracts.ExpectedKey]store.PresentStatus{vxv: store.StatusNoValue}
		settled(t, ratioRun(j), "obs.series_point|VXVCLS")
		got := reading(t, f, vixRatio, kindMarket, "VIXCLS")
		if got.State != "missing_input" || tagOf(got, "missing_input") != "obs.series_point|VXVCLS" || tagOf(got, "input_state") != "absent" {
			t.Fatalf("reading %+v, want missing_input naming the absent series", got)
		}
		clear(figs.calls)
		wrote := f.inserts
		settled(t, ratioRun(j), "obs.series_point|VXVCLS")
		if figs.total() != 0 || f.inserts != wrote {
			t.Fatalf("settled: compute calls %v, %d new readings, want none", figs.calls, f.inserts-wrote)
		}
		f.addPoint("VXVCLS", dayD, 22) // the input changes
		if res := ratioRun(j); res.Err != nil {
			t.Fatalf("after the input arrived: %v", res.Err)
		}
		if got := reading(t, f, vixRatio, kindMarket, "VIXCLS"); got.State != "ok" {
			t.Fatalf("reading %+v, want ok", got)
		}
	})
	t.Run("unreliable", func(t *testing.T) {
		t.Parallel()
		f := world()
		b := &fakeBars{}
		closes := alternating(40)
		closes[35] = 0
		b.addCloses(basisTrades, dayD, closes)
		j := gateJob(t, f, b, realFigs(), rules.New())
		key := []contracts.ExpectedKey{keyOf(hvName, kindUnderlying, "SPY")}
		settled(t, j.Run(context.Background(), dayD, key), "obs.price_bar|SPY")
		got := reading(t, f, hvName, kindUnderlying, "SPY")
		if tagOf(got, "missing_input") != "obs.price_bar|SPY" || tagOf(got, "input_state") != "unreliable" {
			t.Fatalf("reading %+v, want it to name the unreliable bars", got)
		}
	})
}

// easeWorld has one point of every ease series but those of absent; WALCL is weekly, so its point is days old.
func easeWorld(absent ...string) *fx {
	f := world()
	for _, id := range easeSeriesWant {
		day := dayD
		if id == "WALCL" {
			day = shiftDay(dayD, -4)
		}
		if !slices.Contains(absent, id) {
			f.addPoint(id, day, 4)
		}
	}
	return f
}

func runEaseKey(t *testing.T, f *fx, m marks) contracts.JobResult {
	t.Helper()
	st := f.rvStores()
	st.Marks = m
	j := easeJob2(t, st, realFigs(), ease.New(rules.New()))
	return j.Run(context.Background(), dayD, []contracts.ExpectedKey{keyOf("macro.ease", kindMarket, "WALCL")})
}

func wantWaiting(t *testing.T, res contracts.JobResult, input string) {
	t.Helper()
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), "waiting on "+input) {
		t.Fatalf("error %v, want to be waiting on %s", res.Err, input)
	}
}

func TestMissingRequiredInputWaitsOnTheAbsentEaseSeries(t *testing.T) {
	// covers: A4
	t.Parallel()
	wantWaiting(t, runEaseKey(t, easeWorld("BAMLH0A0HYM2"), marks{}), "obs.series_point|BAMLH0A0HYM2")
}

func TestConfirmedMissingInputSettlesOnlyWhenNoneCanCome(t *testing.T) {
	// covers: A5
	t.Parallel()
	dgs := contracts.ExpectedKey{DatasetID: "obs.series_point", SubjectKey: "DGS10"}
	m := marks{dayD: {dgs: store.StatusNoValue}}
	f := easeWorld("DGS10", "BAMLH0A0HYM2")
	wantWaiting(t, runEaseKey(t, f, m), "obs.series_point|BAMLH0A0HYM2")
	if got := reading(t, f, "macro.ease", kindMarket, "WALCL"); tagOf(got, "input_state") != "" {
		t.Fatalf("reading %+v is settled while an input can still come", got)
	}
}

func TestMissingRequiredInputWaitsNamesNoArrivedInput(t *testing.T) {
	// covers: A4
	t.Parallel()
	f := world()
	b := &fakeBars{}
	b.addCloses(basisTrades, dayD, alternating(10))
	j := gateJob(t, f, b, realFigs(), rules.New())
	key := []contracts.ExpectedKey{keyOf(hvName, kindUnderlying, "SPY")}
	for pass := range 2 {
		res := j.Run(context.Background(), dayD, key)
		if res.Err == nil || res.Err.Kind() != contracts.Retryable {
			t.Fatalf("pass %d: error %v, want retryable", pass, res.Err)
		}
		if msg := res.Err.Error(); !strings.Contains(msg, "short_history") || strings.Contains(msg, "waiting on") {
			t.Fatalf("pass %d: %q, want the figure's own reason and no awaited input", pass, msg)
		}
	}
}

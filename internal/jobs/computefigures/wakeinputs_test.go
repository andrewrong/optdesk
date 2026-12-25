package computefigures

import (
	"errors"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/valuationapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// Every figure that can end for a missing input names, through Inputs, the keys whose arrival wakes it.
func TestEveryFigureHasAnInputThatWakesIt(t *testing.T) {
	t.Parallel()
	// covers: A2
	st := world().rvStores()
	st.PriceBars, st.IndexIDs = &fakeBars{}, newIndexes()
	tech := TechDeps{Classify: (&techFake{}).classify, Params: testTechParams}
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	barKeyOf := func(symbol string) string { return "bars:" + symbol }
	figures := map[string]bool{}
	for _, j := range []contracts.Job{
		WithBarKeys(WithTech(easeJob2(t, st, newFigs(), &fakeEase{}), tech), barKeyOf),
		WithBarKeys(valuationJobOf(t, world(), fk.deps(&vFacts{}, []jobs.WatchEntry{entry(vIssuer, vSymbol)})), barKeyOf),
	} {
		d, ok := j.(inputsOf)
		if !ok {
			t.Fatalf("%T declares no inputs", j)
		}
		for _, k := range plan(t, j) {
			name, _, subj, _ := parseReadingKey(k)
			figures[name] = true
			if len(d.Inputs(k)) == 0 {
				t.Errorf("%s of %s: nothing wakes it", name, subj)
			}
		}
	}
	if len(figures) != 21 {
		t.Fatalf("%d figures planned, want 21: %v", len(figures), figures)
	}
}

func TestInputsOfSeriesVolatilityAndValuationFigures(t *testing.T) {
	t.Parallel()
	barKeyOf := func(symbol string) string { return "bars:" + symbol }
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	j := WithBarKeys(valuationJobOf(t, world(), fk.deps(&vFacts{}, []jobs.WatchEntry{entry(vIssuer, vSymbol)})), barKeyOf).(inputsOf)
	key := func(ds, subj string) contracts.ExpectedKey {
		return contracts.ExpectedKey{DatasetID: ds, SubjectKey: subj}
	}
	for _, tc := range []struct {
		figure, kind, subj string
		want               []contracts.ExpectedKey
	}{
		{"market.vix_term_ratio", kindMarket, "VIXCLS", []contracts.ExpectedKey{
			key("obs.series_point", "VIXCLS"), key("obs.series_point", "VXVCLS")}},
		{"market.iv_rv20", kindUnderlying, "NDX", []contracts.ExpectedKey{
			key("obs.series_point", "VXNCLS"), key("readings.reading", "market.rv20|underlying|NDX")}},
		{"market.rv60", kindUnderlying, "SPY", []contracts.ExpectedKey{key("obs.price_bar", "bars:SPY")}},
		{"market.vol_forecast", kindUnderlying, "SPY", []contracts.ExpectedKey{key("obs.price_bar", "bars:SPY")}},
		{"valuation.buy_band", kindUnderlying, vSymbol, []contracts.ExpectedKey{key("obs.fundamental_fact", vIssuer)}},
	} {
		t.Run(tc.figure, func(t *testing.T) {
			t.Parallel()
			// covers: A2
			if got := j.Inputs(keyOf(tc.figure, tc.kind, tc.subj)); !slices.Equal(got, tc.want) {
				t.Fatalf("Inputs = %v, want %v", got, tc.want)
			}
		})
	}
}

func isMissingWait(err error) bool {
	var m contracts.MissingInputError
	return errors.As(err, &m) && m.MissingInput()
}

func TestValuationWaitingOnFactsIsAMissingInput(t *testing.T) {
	t.Parallel()
	// covers: A2
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	res := valuationRun(valuationJobOf(t, world(), fk.deps(&vFacts{}, []jobs.WatchEntry{entry(vIssuer, vSymbol)})))
	if !isMissingWait(res.Err) {
		t.Fatalf("error %v, want a wait for the facts", res.Err)
	}
}

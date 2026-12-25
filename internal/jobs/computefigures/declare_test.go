package computefigures

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/valuationapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

type declarer interface {
	declared(figure, subj string) []contracts.ExpectedKey
}

func TestEveryFigureFamilyDeclaresInputs(t *testing.T) {
	// covers: A6
	t.Parallel()
	st := world().rvStores()
	st.PriceBars, st.IndexIDs = &fakeBars{}, newIndexes()
	tech := TechDeps{Classify: (&techFake{}).classify, Params: testTechParams}
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	entries := []jobs.WatchEntry{entry(vIssuer, vSymbol)}
	planned := map[string]bool{}
	for _, j := range []contracts.Job{
		WithTech(easeJob2(t, st, newFigs(), &fakeEase{}), tech),
		valuationJobOf(t, world(), fk.deps(&vFacts{}, entries)),
	} {
		d, ok := j.(declarer)
		if !ok {
			t.Fatalf("%T declares no inputs", j)
		}
		for _, k := range plan(t, j) {
			name, _, subj, _ := parseReadingKey(k)
			planned[name] = true
			if len(d.declared(name, subj)) == 0 {
				t.Errorf("%s of %s declares no input", name, subj)
			}
		}
	}
	// 2 IV stats, hv30, 6 vol, iv_rv20, 6 market, ease, tech, 3 valuation
	if len(planned) != 21 {
		t.Fatalf("%d figures planned, want 21: %v", len(planned), planned)
	}

	// other subjects' data, two series and two objects can be written down
	j := WithTech(easeJob2(t, st, newFigs(), &fakeEase{}), tech).(declarer)
	key := func(ds, subj string) contracts.ExpectedKey {
		return contracts.ExpectedKey{DatasetID: ds, SubjectKey: subj}
	}
	for _, tc := range []struct {
		figure, subj string
		want         []contracts.ExpectedKey
	}{
		{"market.vix_term_ratio", "VIXCLS", []contracts.ExpectedKey{
			key("obs.series_point", "VIXCLS"), key("obs.series_point", "VXVCLS")}},
		{"market.iv_rv20", "NDX", []contracts.ExpectedKey{
			key("obs.series_point", "VXNCLS"), key("readings.reading", "market.rv20|underlying|NDX")}},
		{"market.vol_edge", "SPY", []contracts.ExpectedKey{
			key("obs.price_bar", "SPY"), key("readings.reading", "market.iv_ibkr|underlying|SPY")}},
		{techName, "NDX_SPX", []contracts.ExpectedKey{key("obs.price_bar", "NDX"), key("obs.price_bar", "SPX")}},
	} {
		if got := j.declared(tc.figure, tc.subj); !slices.Equal(got, tc.want) {
			t.Errorf("%s of %s: %v, want %v", tc.figure, tc.subj, got, tc.want)
		}
	}
}

package computefigures

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

type inputsOf interface {
	Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey
}

func TestInputsDeclaredInToml(t *testing.T) {
	// covers: A1
	t.Parallel()
	barKeyOf := func(symbol string) string { return "index:" + symbol }
	j, ok := WithBarKeys(newJob(t, world(), newFigs()), barKeyOf).(inputsOf)
	if !ok {
		t.Fatal("compute_figures declares no inputs")
	}
	for _, tc := range []struct {
		name string
		key  contracts.ExpectedKey
		want []contracts.ExpectedKey
	}{
		{"ivr of a JP stock", keyOf("market.ivr_ibkr", kindUnderlying, "4063"), []contracts.ExpectedKey{
			{DatasetID: "readings.reading", SubjectKey: "market.iv_ibkr|underlying|4063"}}},
		{"hv30 of XSP", keyOf("market.hv30_own", kindUnderlying, "XSP"), []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "index:XSP"}}},
		{"a market figure", keyOf("market.vix_term_ratio", kindMarket, "VIXCLS"), []contracts.ExpectedKey{
			{DatasetID: "obs.series_point", SubjectKey: "VIXCLS"}, {DatasetID: "obs.series_point", SubjectKey: "VXVCLS"}}},
	} {
		if got := j.Inputs(tc.key); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Inputs = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestInputsOnPriceBarNeedTheProducerKeys(t *testing.T) {
	t.Parallel()
	j, ok := newJob(t, world(), newFigs()).(inputsOf)
	if !ok {
		t.Fatal("compute_figures declares no inputs")
	}
	if got := j.Inputs(keyOf("market.hv30_own", kindUnderlying, "XSP")); len(got) != 0 {
		t.Fatalf("Inputs without a bar key mapping = %v, want none", got)
	}
}

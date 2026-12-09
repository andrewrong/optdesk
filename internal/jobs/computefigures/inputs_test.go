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
	j, ok := newJob(t, world(), newFigs()).(inputsOf)
	if !ok {
		t.Fatal("compute_figures declares no inputs")
	}
	for _, tc := range []struct {
		name string
		key  contracts.ExpectedKey
		want []contracts.ExpectedKey
	}{
		{"iv30 of a JP stock", keyOf("market.iv30_own", kindUnderlying, "4063"), []contracts.ExpectedKey{
			{DatasetID: "obs.option_eod", SubjectKey: "4063"}, {DatasetID: "obs.option_eod_jp", SubjectKey: "4063"},
			{DatasetID: "obs.option_eod_index", SubjectKey: "4063"}, {DatasetID: "obs.quote_snapshot", SubjectKey: "4063"},
		}},
		{"hv30 of XSP", keyOf("market.hv30_own", kindUnderlying, "XSP"), []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "XSP"}}},
		{"a market figure", keyOf("market.vix_term_ratio", kindMarket, "VIXCLS"), nil},
	} {
		if got := j.Inputs(tc.key); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Inputs = %v, want %v", tc.name, got, tc.want)
		}
	}
}

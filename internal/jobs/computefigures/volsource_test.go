package computefigures

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/compute/own"
	"github.com/andrewrong/optdesk/internal/compute/rules"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// fakeVol answers every series id with the same values, all from one source.
type fakeVol struct {
	source vol.Source
	value  float64
}

func (f *fakeVol) VolPoints(_ context.Context, _ string, from, to contracts.Day) ([]vol.Point, error) {
	var out []vol.Point
	for d := from; d <= to; d = shiftDay(d, 1) {
		out = append(out, vol.Point{Day: d, Value: f.value, Source: f.source})
	}
	return out, nil
}

// covers: A6
func TestVolSourceFeedsInputHashAndTag(t *testing.T) {
	t.Parallel()
	f := world()
	v := &fakeVol{source: vol.SourceFred, value: 20}
	st := f.stores()
	st.Vol = v
	j, err := New(st, realFigs(), rules.New(), own.NewUnits(), own.NewSeriesOps(), clockwork.NewFakeClockAt(closeD.Add(20*time.Minute)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	keys := []contracts.ExpectedKey{keyOf("market.vix_pctile_3y", "market", "VIXCLS")}
	j.Run(context.Background(), dayD, keys)
	first := reading(t, f, "market.vix_pctile_3y", "market", "VIXCLS")
	if got := tagOf(first, "source"); got != "fred" {
		t.Fatalf("source tag %q, want fred", got)
	}

	v.source = vol.SourceIBKR
	j.Run(context.Background(), dayD, keys)
	second := reading(t, f, "market.vix_pctile_3y", "market", "VIXCLS")
	if got := tagOf(second, "source"); got != "ibkr" {
		t.Errorf("source tag %q after the switch, want ibkr", got)
	}
	if second.RowsSha256 == first.RowsSha256 {
		t.Errorf("input hash did not change with the source: %s", second.RowsSha256)
	}
	if second.Subject != "VIXCLS" {
		t.Errorf("subject %q, want VIXCLS", second.Subject)
	}
}

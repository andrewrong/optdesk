package optionopen

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// retire marks the stored contract of the strike retired, as the list job's reconcile does.
func (r *planRig) retire(id int64, strike string) {
	refs := r.opts.refs[id]
	for i := range refs {
		if refs[i].Strike == strike {
			refs[i].Retired = true
		}
	}
}

func TestPlanSkipsRetiredContract(t *testing.T) { // covers: A6
	t.Parallel()
	r := newPlanRig()
	id := r.seed(t, 100, putStrikes...)
	r.retire(id, "99.0")
	r.run(t, r.job(t, "AAPL"))
	if len(r.plans.items) == 0 {
		t.Fatal("the other strikes are planned")
	}
	for _, it := range r.plans.items {
		if it.InstrumentID == int(id*10000+6) {
			t.Fatal("a retired contract is in the plan")
		}
	}
}

type fixedLister []openquote.OptionRef

func (f fixedLister) ListOptions(context.Context, int64) ([]openquote.OptionRef, error) {
	return f, nil
}

func TestChainCacheOfThePullAndTheGapSkipsRetiredContracts(t *testing.T) { // covers: A6
	t.Parallel()
	live := openquote.OptionRef{InstrumentID: 1, Strike: "100", Right: "C", Expiry: contracts.Day("2026-12-18")}
	gone := openquote.OptionRef{InstrumentID: 2, Strike: "95", Right: "C", Expiry: contracts.Day("2026-12-18"), Retired: true}
	got, err := newChainCache(fixedLister{live, gone}).ListOptions(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].InstrumentID != 1 {
		t.Fatalf("got %+v, want the live contract only", got)
	}
}

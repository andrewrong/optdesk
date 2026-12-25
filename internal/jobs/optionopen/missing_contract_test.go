package optionopen

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
)

func TestOpenWritesMissingContractReasons(t *testing.T) {
	t.Parallel()
	// covers: A2
	s := seed(1, 20)
	b := newFake(100)
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i, c := range cs {
			if c.Strike == "90" { // one of the twenty contracts of the scope is not collected
				qs[i] = broker.Quote{Contract: c, Status: broker.StatusNoData, ReceivedAt: b.clk.Now()}
			}
		}
		return qs, nil
	}
	w := &fakeReasons{}
	j, err := NewPull(PullDeps{Broker: b, Plans: s, Contracts: s, Writer: s, Instruments: s, Clock: b.clk, Reasons: w})
	if err != nil {
		t.Fatal(err)
	}
	res := runAll(t, j)
	if res.Err != nil || res.Returned != 20 || res.Usable != 19 {
		t.Fatalf("result %+v, want 20 expected and 19 collected", res)
	}
	keys, _, _ := j.Plan(context.Background(), pullDay)
	rows := w.sets[string(pullDay)+"|"+PullDatasetID+"|"+keys[0].SubjectKey]
	if len(rows) != 1 || rows[0].Code != "missing_contract" || rows[0].Scope != "contract:S1    261211P00090000" {
		t.Fatalf("reason rows %+v", rows)
	}
}

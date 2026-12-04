package fxrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

type rowAdapter struct {
	rows []sources.Row
	reqs []sources.SeriesRequest
}

func (a *rowAdapter) Name() string { return "ibkr" }
func (a *rowAdapter) Fetch(_ context.Context, r sources.SeriesRequest) ([]sources.Row, error) {
	a.reqs = append(a.reqs, r)
	return a.rows, nil
}

func TestPrimaryFetchGoesThroughAdapter(t *testing.T) {
	t.Parallel()
	// covers: A1
	h := &fakeHistory{}
	st := &memFx{}
	j := buildJob(t, &fakeBroker{listed: true}, h, st)
	a := &rowAdapter{rows: []sources.Row{{
		Kind: sources.KindFX, Key: pair, Day: "2026-11-09", Values: map[string]string{"close": "154.2500"}, Status: "ok", Source: "ibkr",
	}}}
	if !WithAdapter(j, a) {
		t.Fatal("WithAdapter refused a job New built")
	}
	res := j.Run(context.Background(), runDay, []contracts.ExpectedKey{{DatasetID: datasetID, SubjectKey: pair}})
	if res.Err != nil || res.Usable != 1 {
		t.Fatalf("result %+v", res)
	}
	if len(h.queries) != 0 || len(a.reqs) != 1 || a.reqs[0].Kind != sources.KindFX || a.reqs[0].Key != pair || a.reqs[0].To != runDay {
		t.Fatalf("history queries %d, adapter requests %+v", len(h.queries), a.reqs)
	}
	if len(st.rows) != 1 || st.rows[0].Rate != "154.2500" || string(st.rows[0].Source) != sourceMidpoint {
		t.Fatalf("rows %+v", st.rows)
	}
}

func TestWithAdapterRefusesForeignJob(t *testing.T) {
	t.Parallel()
	if WithAdapter(nil, &rowAdapter{}) {
		t.Fatal("a nil job was accepted")
	}
}

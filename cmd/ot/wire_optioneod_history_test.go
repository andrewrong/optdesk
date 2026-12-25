package main

import (
	"context"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
)

// silentOptionBroker is storedBroker with option quotes of which no field arrives.
type silentOptionBroker struct{ *storedBroker }

func (b silentOptionBroker) Snapshot(ctx context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	qs, err := b.storedBroker.Snapshot(ctx, kind, cs)
	if kind == broker.KindOptionEod {
		for i := range qs {
			qs[i].Bid, qs[i].Ask, qs[i].Last, qs[i].UndPrice = nil, nil, nil, nil
		}
	}
	return qs, err
}

// The reader role of option_eod gives the job the history of its contracts: a silent contract that was never quoted
// is one nobody quotes, so a stock of such contracts is done.
func TestOptionEodReadsQuoteHistoryThroughTheReader(t *testing.T) {
	// covers: A4
	t.Parallel()
	var rows []contracts.OptionEod
	for _, strike := range []string{"95", "100", "105"} {
		for _, right := range []string{"C", "P"} {
			rows = append(rows, contracts.OptionEod{SessionDay: types.SerializableDate{Time: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)},
				UnderlyingID: 5000001, Status: 2,
				InstrumentID: int(storedConID(broker.Contract{Strike: strike, Right: right})) + 5000000})
		}
	}
	a, logs := testApp(t, "")
	a.deps.newOptionEodWatch = optioneod.NewWithWatchSymbols
	f := jobFactory{d: a.deps, inst: storedInst{}, eod: storedEodWriter{}}.
		withList(listRowsOf(jobs.WatchEntry{Market: "US", Contract: broker.Contract{Symbol: "AAA", SecType: "STK", Exchange: "SMART", Currency: "USD", ConID: 1}})...)
	f.clk = fakeClock{time.Date(2026, 11, 19, 22, 0, 0, 0, time.UTC)}
	f.compute.OptionEod = readerEod{rows: rows}
	j, err := f.optionEod(silentOptionBroker{&storedBroker{}})
	if err != nil {
		t.Fatal(err)
	}
	day := contracts.Day("2026-11-19")
	keys, _, err := j.Plan(context.Background(), day)
	if err != nil || len(keys) == 0 {
		t.Fatalf("plan: %v %v", keys, err)
	}
	if res := j.Run(context.Background(), day, keys[:1]); res.Err != nil || res.Returned == 0 || res.Usable != res.Returned {
		t.Fatalf("result %+v, want every silent contract answered\n%s", res, logs)
	}
}

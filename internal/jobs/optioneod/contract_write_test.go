package optioneod

import (
	"context"
	"sort"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// putterReader is a stored-contract reader that also keeps the contracts written to it.
type putterReader struct {
	*fakeContractReader
	mu   sync.Mutex
	puts []openquote.OptionRef
}

func (p *putterReader) PutOption(_ context.Context, r openquote.OptionRef) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.puts = append(p.puts, r)
	return nil
}

func TestEodResolvedConidWritesOptionContract(t *testing.T) {
	t.Parallel()
	// covers: A5
	r, rd, pairs := storedRig(t, 2, 1) // the first 2 of the 4 pairs are stored, the other 2 are resolved at run time
	w := &putterReader{fakeContractReader: rd}
	in := fakeInstruments{conIDs: map[int64]int64{7000: conID(pairs[0]), 7001: conID(pairs[1])}}
	if _, err := WithContracts(r.job, w, in); err != nil {
		t.Fatal(err)
	}
	if res := r.run(testDay, testKey); res.Err != nil {
		t.Fatalf("result %+v", res)
	}
	if len(w.puts) != 2 {
		t.Fatalf("contracts written %+v, want the 2 resolved at run time", w.puts)
	}
	sort.Slice(w.puts, func(i, j int) bool { return w.puts[i].Right < w.puts[j].Right })
	for i, p := range pairs[2:] {
		got := w.puts[i]
		want := openquote.OptionRef{UnderlyingID: 6000001, Currency: "USD", Exchange: "SMART", TradingClass: "TEST", Multiplier: "100",
			Expiry: "2026-11-06", Strike: p.Strike, Right: p.Right, InstrumentID: conID(p) + 5000000}
		if got != want {
			t.Fatalf("written %+v, want %+v", got, want)
		}
	}
}

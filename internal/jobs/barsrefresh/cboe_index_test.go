package barsrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

var cboeIndexConIDs = map[string]int64{
	"VIX": 13455763, "VXN": 13455757, "RVX": 41492901, "VIX3M": 47511905, "VIX9D": 322592334,
	"VVIX": 105068053, "SKEW": 84597750, "OVX": 53485110, "GVZ": 55779501, "N225": 14087999,
}

// covers: A1
func TestManifestListsCboeVolIndexes(t *testing.T) {
	t.Parallel()
	m, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, ix := range m.Indexes {
		count[ix.Symbol]++
		if ix.ConID != 0 {
			t.Errorf("index %s sets con_id %d; it must stay 0 so the id is written back", ix.Symbol, ix.ConID)
		}
	}
	for sym := range cboeIndexConIDs {
		if count[sym] != 1 {
			t.Errorf("index %s listed %d times, want once", sym, count[sym])
		}
	}
	for _, sym := range []string{"SPX", "NDX", "RUT"} {
		if count[sym] != 1 {
			t.Errorf("index %s listed %d times, want once", sym, count[sym])
		}
	}
	if count["VXD"] != 0 {
		t.Error("VXD must not be collected")
	}
}

// symbolBroker resolves a contract to the con id of its symbol.
type symbolBroker struct {
	broker.Broker
}

func (symbolBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = cboeIndexConIDs[c.Symbol]
	return broker.Resolved{Listed: true, Contract: c}, nil
}

// covers: A2
func TestIndexConIDWrittenBack(t *testing.T) {
	t.Parallel()
	book := &conBook{ids: map[string]int64{}}
	h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
	j := indexJob(t, symbolBroker{}, book, h)
	var keys []string
	for sym := range cboeIndexConIDs {
		keys = append(keys, "index:"+sym)
	}
	if res := j.Run(context.Background(), runDay, keysOf(keys...)); res.Err != nil {
		t.Fatal(res.Err)
	}
	got := map[string]bool{}
	for _, r := range book.recorded {
		got[r] = true
	}
	for sym, id := range cboeIndexConIDs {
		if want := "index:" + sym + "=" + itoa(id); !got[want] {
			t.Errorf("%s not written back; recorded %v", want, book.recorded)
		}
	}
}

// covers: A4
func TestCboeIndexDeepensInPieces(t *testing.T) {
	t.Parallel()
	h := &fakeHistory{answer: func(q broker.BarQuery) ([]broker.Bar, error) {
		switch {
		case q.End == "":
			return []broker.Bar{mkbar(string(runDay), "10.0000")}, nil
		case q.End == dayOf(-401):
			return []broker.Bar{mkbar(dayOf(-1000), "5.0000"), mkbar(q.End, "6.0000")}, nil
		}
		return nil, textErr{noData162, contracts.Permanent}
	}}
	st := &memBars{rows: storedFor(13455763, 400, 1)}
	book := &conBook{ids: map[string]int64{"index:VIX": 13455763}}
	j, err := newJob(&fixedBroker{id: 1}, h, book, st, st, nil, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	jb := j.(*job)
	if res := jb.Run(context.Background(), runDay, keysOf("index:VIX")); res.Err != nil {
		t.Fatal(res.Err)
	}
	// Second day: the first pull is stored, deepen goes back from the oldest stored day.
	if res := jb.Run(context.Background(), "2026-11-10", keysOf("index:VIX")); res.Err != nil {
		t.Fatal(res.Err)
	}
	ps := pieces(h)
	if len(ps) == 0 {
		t.Fatal("no deepening piece was asked")
	}
	for _, p := range ps {
		if p.DurationDays > 730 {
			t.Fatalf("piece %+v longer than 730 days", p)
		}
	}
	if len(ps) != 2 {
		t.Fatalf("want one piece with data and one that ends on error 162, got %+v", ps)
	}
}

// covers: A5
func TestCboeIndexCalendarIsXnys(t *testing.T) {
	t.Parallel()
	m, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	cal := map[string]string{}
	for _, ix := range m.Indexes {
		cal[ix.Symbol], _ = calendarOf(broker.Contract{SecType: ix.SecType, Exchange: ix.Exchange, Currency: ix.Currency, Symbol: ix.Symbol})
	}
	for sym := range cboeIndexConIDs {
		want := "XNYS"
		if sym == "N225" {
			want = "XTKS"
		}
		if got := cal[sym]; got != want {
			t.Errorf("%s on %q, want %q", sym, got, want)
		}
	}
}

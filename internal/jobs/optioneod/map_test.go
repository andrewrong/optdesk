package optioneod

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestStatusMapping(t *testing.T) {
	t.Parallel()
	v := 1.0
	cases := []struct {
		name   string
		q      broker.Quote
		status int
		code   string
	}{
		{"ok", broker.Quote{Status: broker.StatusOK, Last: &v}, 1, ""},
		{"partial", broker.Quote{Status: broker.StatusPartial, Last: &v}, 1, ""},
		{"no data", broker.Quote{Status: broker.StatusNoData}, 2, ""},
		{"no subscription", broker.Quote{Status: broker.StatusNoSubscription}, 5, "NO_SUBSCRIPTION"},
		{"timeout", broker.Quote{Status: broker.StatusTimeout}, 5, "TIMEOUT"},
		{"error", broker.Quote{Status: broker.StatusError}, 5, "ERROR"},
		{"disconnected", broker.Quote{Status: broker.StatusDisconnected}, 5, "DISCONNECTED"},
		{"ibkr code", broker.Quote{Status: broker.StatusError, ErrorCode: 354}, 5, "354"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, code := statusOf(tc.q)
			if s != tc.status || (tc.code == "") != (code == nil) || (code != nil && *code != tc.code) {
				t.Fatalf("got %d %v", s, code)
			}
		})
	}
}

func TestEmptyQuoteStatus(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	for _, st := range []broker.Status{broker.StatusOK, broker.StatusPartial} {
		t.Run(fmt.Sprintf("%d empty", st), func(t *testing.T) {
			t.Parallel()
			q := broker.Quote{Status: st, Volume: f(4), OpenInterest: f(5), BidSize: f(6)}
			r := mapRow(q, 1, 2, day, uuid.New(), "USD")
			if r.Status != 2 || r.ErrorCode != nil {
				t.Fatalf("status %d code %v, want 2 nil", r.Status, r.ErrorCode)
			}
			if r.Volume == nil || *r.Volume != 4 || r.OpenInterest == nil || *r.OpenInterest != 5 || r.BidSize == nil || *r.BidSize != 6 {
				t.Fatalf("volume, open interest and size must still be written: %v %v %v", r.Volume, r.OpenInterest, r.BidSize)
			}
		})
		t.Run(fmt.Sprintf("%d last only", st), func(t *testing.T) {
			t.Parallel()
			if s, code := statusOf(broker.Quote{Status: st, Last: f(3)}); s != 1 || code != nil {
				t.Fatalf("got %d %v, want 1 nil", s, code)
			}
		})
	}
}

func TestMapRow(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	ev := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	q := broker.Quote{Status: broker.StatusOK, MarketDataType: 2, Generation: 7, ReceivedAt: ev.Add(time.Minute), EventTs: &ev,
		Bid: f(1), Ask: f(2), Last: f(3), Close: f(9), Volume: f(4), OpenInterest: f(5), BidSize: f(6), AskSize: f(7), LastSize: f(8),
		ImpliedVol: f(0.2), Delta: f(0.5), Gamma: f(0.1), Vega: f(0.3), Theta: f(-0.4), UndPrice: f(100)}
	cid := uuid.New()
	r := mapRow(q, 11, 22, time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), cid, "USD")
	got := []any{r.InstrumentID, r.UnderlyingID, r.Generation, r.MarketDataType, r.Status, r.ErrorCode == nil, r.SnapshotKind, r.Currency,
		r.UnderlyingCcy, r.CaptureID, r.SessionDay.Format(time.DateOnly), r.EventTs.Equal(ev)}
	want := []any{11, 22, 7, 2, 1, true, "off_session", "USD", "USD", cid.String(), "2026-11-06", true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("row %v, want %v", got, want)
	}
	gotN := []float64{*r.Bid, *r.Ask, *r.Last, *r.Volume, *r.OpenInterest, *r.BidSize, *r.AskSize, *r.IvDecimal, *r.Delta, *r.Gamma,
		*r.VegaPerVolPoint, *r.ThetaPerCalendarDay, *r.UnderlyingPrice}
	wantN := []float64{1, 2, 3, 4, 5, 6, 7, 0.2, 0.5, 0.1, 0.3, -0.4, 100}
	if !reflect.DeepEqual(gotN, wantN) {
		t.Fatalf("numbers %v, want %v", gotN, wantN)
	}
	nils := []any{r.IvBidDecimal, r.IvMidDecimal, r.IvAskDecimal, r.TermsVersionID, r.OiAsofDate}
	for i, v := range nils {
		if !reflect.ValueOf(v).IsNil() {
			t.Fatalf("unfilled column %d must stay nil", i)
		}
	}
	if r.UnderlyingEventTs == nil || !r.UnderlyingEventTs.Equal(ev) {
		t.Fatalf("underlying_event_ts %v, want the quote's event time %v (its UndPrice is kept)", r.UnderlyingEventTs, ev)
	}
	if got := mapRow(broker.Quote{}, 1, 1, time.Time{}, cid, "USD"); got.EventTs != nil {
		t.Fatal("nil event_ts stays nil")
	}
}

func TestWithUnderlyingPrice(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name  string
		und   *float64
		price float64
		own   bool
		want  *float64
	}{
		{"nil takes the price", nil, 150, false, f(150)},
		{"stock price beats the quote's UndPrice", f(100), 150, true, f(150)},
		{"fallback price keeps the quote's UndPrice", f(100), 150, false, f(100)},
		{"zero price leaves nil", nil, 0, true, nil},
		{"negative price leaves nil", nil, -1, false, nil},
		{"zero own price keeps the quote's UndPrice", f(100), 0, true, f(100)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			row := mapRow(broker.Quote{UndPrice: tc.und}, 1, 2, time.Time{}, uuid.New(), "USD")
			got := withUnderlyingPrice(row, tc.price, tc.own, nil).UnderlyingPrice
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOsiSymbol(t *testing.T) {
	t.Parallel()
	got, err := osiSymbol(broker.Contract{Symbol: "TEST", Expiry: "20261106", Right: "C", Strike: "95"})
	if err != nil || got != "TEST  261106C00095000" || len(got) != 21 {
		t.Fatalf("got %q %v", got, err)
	}
	got, _ = osiSymbol(broker.Contract{Symbol: "SPY", Expiry: "20271217", Right: "P", Strike: "1234.5"})
	if got != "SPY   271217P01234500" {
		t.Fatalf("got %q", got)
	}
	if _, err := osiSymbol(broker.Contract{Symbol: "TEST", Expiry: "bad", Right: "C", Strike: "x"}); err == nil {
		t.Fatal("want error")
	}
}

func TestOSISymbolShareClass(t *testing.T) {
	t.Parallel()
	c := broker.Contract{Symbol: "BRK B", Expiry: "20261120", Right: "C", Strike: "500"}
	got, err := osiSymbolWith(c, "BRKB")
	if err != nil || got != "BRKB  261120C00500000" || len(got) != 21 {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := osiSymbolWith(c, "TOOLONG"); err == nil {
		t.Fatal("a root over 6 is refused")
	}
}

func TestChainOfShareClass(t *testing.T) {
	t.Parallel()
	chains := []broker.Chain{
		{Exchange: "SMART", TradingClass: "BRK B"},
		{Exchange: "SMART", TradingClass: "BRKB"},
	}
	u := underlying{Symbol: "BRK B", Exchange: "SMART"}
	got, class, ok := manifest{}.chainOfRoot(chains, u, "BRKB")
	if !ok || class != "BRKB" || got.TradingClass != "BRKB" {
		t.Fatalf("got %+v %q %v", got, class, ok)
	}
	got, class, ok = manifest{TradingClass: "BRK B"}.chainOfRoot(chains, u, "BRKB")
	if !ok || class != "BRK B" || got.TradingClass != "BRK B" {
		t.Fatalf("manifest class wins: got %+v %q %v", got, class, ok)
	}
}

func TestCaptureIDValue(t *testing.T) {
	t.Parallel()
	k := contracts.ExpectedKey{DatasetID: "obs.option_eod", SubjectKey: "TEST"}
	want := uuid.NewSHA1(uuid.NameSpaceOID, []byte("2026-11-06|obs.option_eod|TEST|1100"))
	if captureID("2026-11-06", k, "1100") != want {
		t.Fatal("capture id is the SHA1 uuid of day|dataset|subject|slot")
	}
}

func TestSnapshotKindFromQuote(t *testing.T) {
	t.Parallel()
	for mdt, want := range map[int]string{1: "session", 2: "off_session", 3: "off_session", 4: "off_session"} {
		q := broker.Quote{MarketDataType: mdt, ReceivedAt: time.Date(2026, 11, 6, 15, 0, 0, 0, time.UTC)}
		row := mapRow(q, 1, 2, time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), captureID("2026-11-06", testKey, "1100"), "USD")
		if row.SnapshotKind != want {
			t.Fatalf("market data type %d: snapshot_kind %q, want %q", mdt, row.SnapshotKind, want)
		}
	}
}

func TestOSISymbolClassRoot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, class, root, want string }{
		{"weekly class begins with the root", "SPXW", "SPX", "SPXW"},
		{"adjusted class begins with the root", "AAPL1", "AAPL", "AAPL1"},
		{"class equal to the root", "AAPL", "AAPL", "AAPL"},
		{"class of 6 characters", "ABCDE1", "ABCDE", "ABCDE1"},
		{"class over 6 characters", "ABCDEFG", "ABCDE", "ABCDE"},
		{"unrelated class", "2330", "TSMC", "TSMC"},
		{"empty class", "", "AAPL", "AAPL"},
	} {
		if got := osiRootOf(tc.class, tc.root); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	c := broker.Contract{Symbol: "SPX", Expiry: "20261120", Right: "C", Strike: "5000", TradingClass: "SPXW"}
	std := c
	std.TradingClass = "SPX"
	a, err1 := osiSymbolWith(c, osiRootOf(c.TradingClass, "SPX"))
	b, err2 := osiSymbolWith(std, osiRootOf(std.TradingClass, "SPX"))
	if err1 != nil || err2 != nil || a == b || a != "SPXW  261120C05000000" {
		t.Fatalf("got %q %q %v %v", a, b, err1, err2)
	}
}

// stockQuoteBroker answers the underlying snapshot with stock and gives every option quote UndPrice 358.32.
type stockQuoteBroker struct {
	*fakeBroker
	stock broker.Quote
}

func (s *stockQuoteBroker) Snapshot(ctx context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	if kind == broker.KindSnapshot {
		q := s.stock
		q.Contract = cs[0]
		return []broker.Quote{q}, nil
	}
	qs, err := s.fakeBroker.Snapshot(ctx, kind, cs)
	for i := range qs {
		qs[i].UndPrice = new(358.32)
	}
	return qs, err
}

func underlyingPrices(t *testing.T, stock broker.Quote) []float64 {
	t.Helper()
	r := newRig(t, "2026-11-06 17:00")
	r.b.chains[0].Strikes = append(r.b.chains[0].Strikes, "335", "340", "350", "355", "360")
	r.job.b = &stockQuoteBroker{fakeBroker: r.b, stock: stock}
	if res := r.run(testDay, testKey); res.Err != nil || res.Returned == 0 {
		t.Fatalf("%+v", res)
	}
	var out []float64
	for i, row := range r.w.all() {
		if row.UnderlyingPrice == nil {
			t.Fatalf("row %d has no underlying_price", i)
		}
		out = append(out, *row.UnderlyingPrice)
	}
	return out
}

func TestUnderlyingPriceIsTheStockPrice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		stock broker.Quote
		want  float64
	}{
		{"last", broker.Quote{Last: new(float64(339)), Close: new(352.09)}, 339},
		{"close when last is absent", broker.Quote{Close: new(352.09)}, 352.09},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for i, got := range underlyingPrices(t, tc.stock) {
				if got != tc.want {
					t.Fatalf("row %d underlying_price %v, want %v", i, got, tc.want)
				}
			}
		})
	}
}

func TestUnderlyingPriceFallsBackToQuoteUndPrice(t *testing.T) {
	t.Parallel()
	got := underlyingPrices(t, broker.Quote{Bid: new(float64(350)), Ask: new(float64(352))})
	for i, v := range got {
		if v != 358.32 {
			t.Fatalf("row %d underlying_price %v, want 358.32", i, v)
		}
	}
}

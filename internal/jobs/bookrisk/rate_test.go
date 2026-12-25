package bookrisk

import (
	"context"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/strategy"
	"github.com/andrewrong/optdesk/internal/strategy/risk/bsm"
	"github.com/andrewrong/optdesk/internal/strategy/risk/stress"
)

// sampleDay is the session of the captured option quotes.
const sampleDay = contracts.Day("2026-12-24")

// sampleRows are the rows of a captured tab-separated query result, by column name.
func sampleRows(t *testing.T, path string) []map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	head := strings.Split(lines[0], "\t")
	var out []map[string]string
	for _, l := range lines[1:] {
		row := map[string]string{}
		for i, v := range strings.Split(l, "\t") {
			if v != "NULL" {
				row[head[i]] = v
			}
		}
		out = append(out, row)
	}
	return out
}

func number(t *testing.T, s string) *float64 {
	t.Helper()
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

// seriesPoints answers the points it holds that lie in the range asked.
type seriesPoints []contracts.SeriesPoint

func (s seriesPoints) SeriesPoints(_ context.Context, _ string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, p := range s {
		if d := contracts.Day(p.ObservationDate.Format(dayLayout)); d >= from && d <= to {
			out = append(out, p)
		}
	}
	return out, nil
}

func sampleSeries(t *testing.T) seriesPoints {
	t.Helper()
	var out seriesPoints
	for _, r := range sampleRows(t, "testdata/dgs3mo.txt") {
		out = append(out, contracts.SeriesPoint{ObservationDate: date(r["observation_date"]), Value: number(t, r["value"])})
	}
	return out
}

// sampleBook loads a book holding one short contract of each captured quote, with the given rate series.
func sampleBook(t *testing.T, series seriesPoints) strategy.RiskBook {
	t.Helper()
	w := newWorld()
	w.ledger["mine"] = []store.FlexTradeRow{{TransactionID: "t1", Revision: 1, Attributes: `{}`}}
	w.stockIDs = map[string]int64{}
	for i, r := range sampleRows(t, "testdata/option_eod_2026-12-24.txt") {
		under, id := r["trading_class"], int64(100+i)
		if _, ok := w.stockIDs[under]; !ok {
			w.stockIDs[under] = int64(1 + i)
		}
		w.positions["mine"] = append(w.positions["mine"], compute.LedgerPosition{PositionID: strconv.Itoa(i), Alias: "mine",
			Underlying: under, Status: "open", Right: r["right"], Expiry: r["expiry"], Strike: r["strike"], Quantity: "-1",
			Multiplier: r["multiplier"], Currency: "USD"})
		w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: under, SecType: "OPTION", Currency: "USD",
			Right: r["right"], Strike: r["strike"], Expiry: r["expiry"], Quantity: "-1"})
		w.eod[w.stockIDs[under]] = append(w.eod[w.stockIDs[under]], contracts.OptionEod{InstrumentID: int(id),
			SessionDay: date(r["session_day"]), Bid: number(t, r["bid"]), Ask: number(t, r["ask"]),
			UnderlyingPrice: number(t, r["underlying_price"])})
		w.terms = append(w.terms, store.OptionTerms{InstrumentID: id, Right: r["right"], Strike: r["strike"],
			ExpirationDate: contracts.Day(r["expiry"])})
	}
	st := w.stores()
	st.Series, st.Account = series, newestCapture{accountFake{w}}
	j, err := New(st, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	l, err := j.(*job).load(context.Background(), "mine", sampleDay)
	if err != nil {
		t.Fatal(err)
	}
	return l.book
}

func TestBookRiskRateIsFraction(t *testing.T) {
	t.Parallel()
	// covers: A1
	if got := sampleBook(t, sampleSeries(t)).Rate; got != "0.0445" {
		t.Fatalf("rate = %q, want 0.0445", got)
	}
}

func isTSMPut(h strategy.RiskHolding) bool {
	return h.Underlying == "TSM" && h.Option.Strike == "380" && h.Option.Expiry == "2027-09-17"
}

func TestBookRiskLongDatedPutIsStressed(t *testing.T) {
	t.Parallel()
	// covers: A2
	b := sampleBook(t, sampleSeries(t))
	i := slices.IndexFunc(b.Holdings, isTSMPut)
	if i < 0 {
		t.Fatal("the TSM put is not held")
	}
	b.Holdings = b.Holdings[i : i+1]
	out := stress.New(bsm.New()).Stress(b)
	if len(out.Excluded) != 0 || len(out.Classes) != 1 {
		t.Fatalf("excluded %+v, classes %d", out.Excluded, len(out.Classes))
	}
}

func TestBookRiskZeroMoveIsFlat(t *testing.T) {
	t.Parallel()
	// covers: A3
	b := sampleBook(t, sampleSeries(t))
	solved := 0
	for _, h := range b.Holdings {
		exp, run := date(h.Option.Expiry), date(string(sampleDay))
		years := strconv.FormatFloat(exp.Sub(run.Time).Hours()/24/365, 'f', 12, 64)
		// the legs that have a volatility at the true rate
		if _, err := bsm.New().Implied(h.Option.Right, h.Spot, h.Option.Strike, years, "0.0445", h.Mark); err != nil {
			continue
		}
		solved++
		one := b
		one.Holdings = []strategy.RiskHolding{h}
		out := stress.New(bsm.New()).Stress(one)
		if len(out.Classes) != 1 {
			t.Errorf("%s %s %s: excluded %+v", h.Underlying, h.Option.Strike, h.Option.Expiry, out.Excluded)
			continue
		}
		for _, p := range out.Classes[0].Ladder {
			if v := number(t, p.PnL); p.Move == "0" && math.Abs(*v) > 0.01 {
				t.Errorf("%s %s %s: PnL at move 0 = %s", h.Underlying, h.Option.Strike, h.Option.Expiry, p.PnL)
			}
		}
	}
	if solved < 2 || !slices.ContainsFunc(b.Holdings, isTSMPut) {
		t.Fatalf("only %d legs have a volatility", solved)
	}
}

func TestBookRiskNoRateStaysEmpty(t *testing.T) {
	t.Parallel()
	for name, series := range map[string]seriesPoints{
		"no point":              nil,
		"a point with no value": {{ObservationDate: date("2026-12-22")}},
		"only an old point":     {{ObservationDate: date("2026-11-02"), Value: new(4.45)}},
	} {
		b := sampleBook(t, series)
		if b.Rate != "" || len(b.Holdings) != 7 {
			t.Fatalf("%s: rate %q, %d holdings", name, b.Rate, len(b.Holdings))
		}
		if out := stress.New(bsm.New()).Stress(b); len(out.Classes) == 0 {
			t.Fatalf("%s: nothing stressed: %+v", name, out.Excluded)
		}
	}
}

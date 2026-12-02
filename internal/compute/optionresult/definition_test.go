package optionresult

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
)

var testNow = time.Date(2026, 6, 17, 15, 0, 0, 0, time.UTC) // Wednesday

func leg(id, cur, qty, prem, comm, realized, status string, opened, closed contracts.Day, openFillPx string) compute.LedgerPosition {
	p := compute.LedgerPosition{
		PositionID: id, Currency: cur, Quantity: qty, Multiplier: "100", PremiumIncome: prem, Commissions: comm,
		RealizedPnL: realized, Status: status, OpenedOn: opened, ClosedOn: closed,
		Fills: []compute.LedgerFill{{Day: opened, Action: "open", Quantity: qty, Price: openFillPx, Commission: comm}},
	}
	return p
}

func fx(rate string) FxBook {
	return FxBook{
		Latest: map[string]FxQuote{"USDJPY": {Rate: rate, Day: "2026-06-17", QuotedAt: testNow}},
		Daily: map[string]map[contracts.Day]string{"USDJPY": {
			"2026-03-02": "100", "2026-03-03": "110",
		}},
	}
}

func TestClosedUsesOpenDayRate(t *testing.T) {
	t.Parallel()
	// opened 2026-03-04 (after 03-03 row: 110), closed in June; realized 11000 JPY -> 100 USD
	p := leg("a:1:1", "JPY", "-1", "12000.0000", "1000.0000", "11000.0000", "closed", "2026-03-04", "2026-06-10", "120")
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: []compute.LedgerPosition{p}, Pairs: fxpairs.Default(), FX: fx("150"), Now: testNow})
	if len(got.Gaps) != 0 {
		t.Fatalf("gaps %+v", got.Gaps)
	}
	if len(got.Months) != 1 || got.Months[0].Month != "2026-06" || got.Months[0].Realized != "100.0000" {
		t.Fatalf("months %+v", got.Months)
	}
	if w := got.Windows[0]; w.Realized != "100.0000" || w.ClosedPieces != 1 {
		t.Fatalf("month window %+v", w)
	}
}

func TestClosedBeforeFxStartUsesFlexRate(t *testing.T) {
	t.Parallel()
	p := leg("a:1:1", "JPY", "-1", "12000.0000", "1000.0000", "11000.0000", "expired", "2026-02-01", "2026-06-10", "120")
	in := IncomeInput{Positions: []compute.LedgerPosition{p}, Pairs: fxpairs.Default(), FX: fx("150"), Now: testNow}
	in.FlexRate = map[string]string{"a:1:1": "0.0075"}
	got := (OptionIncomeDefinition{}).Income(in)
	if got.Windows[1].Realized != "82.5000" {
		t.Fatalf("ytd %+v", got.Windows[1])
	}
	in.FlexRate = nil
	got = (OptionIncomeDefinition{}).Income(in)
	if len(got.Gaps) != 1 || got.Gaps[0].Reason != GapNoFlexRate || got.Windows[1].ClosedPieces != 0 {
		t.Fatalf("want a gap, got %+v / %+v", got.Gaps, got.Windows[1])
	}
}

func TestOpenUsesLatestRateAndGaps(t *testing.T) {
	t.Parallel()
	fridayBook := FxBook{Latest: map[string]FxQuote{"USDJPY": {Rate: "150", Day: "2026-06-12"}}}
	p := leg("a:2:1", "JPY", "-1", "15000.0000", "0.0000", "", "open", "2026-06-02", "", "150")
	cases := []struct {
		name string
		book FxBook
		now  time.Time
		prem string
		gap  string
	}{
		{"fresh", fx("150"), testNow, "100.0000", ""},
		{"missing", FxBook{}, testNow, "0.0000", GapNoRate},
		{"stale on tuesday", fridayBook, time.Date(2026, 6, 16, 15, 0, 0, 0, time.UTC), "0.0000", GapStaleRate},
		{"weekend friday value ok", fridayBook, time.Date(2026, 6, 14, 15, 0, 0, 0, time.UTC), "100.0000", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: []compute.LedgerPosition{p}, Pairs: fxpairs.Default(), FX: c.book, Now: c.now})
			if got.OpenPremium != c.prem {
				t.Fatalf("premium %s", got.OpenPremium)
			}
			if (c.gap == "") != (len(got.Gaps) == 0) || (c.gap != "" && got.Gaps[0].Reason != c.gap) {
				t.Fatalf("gaps %+v", got.Gaps)
			}
		})
	}
}

func TestNewPairByConfigOnly(t *testing.T) {
	t.Parallel()
	p := leg("a:3:1", "CNH", "-1", "720.0000", "0.0000", "", "open", "2026-06-02", "", "7.2")
	book := FxBook{Latest: map[string]FxQuote{"USDCNH": {Rate: "7.2", Day: "2026-06-17"}}}
	in := IncomeInput{Positions: []compute.LedgerPosition{p}, Pairs: fxpairs.Default(), FX: book, Now: testNow}
	if got := (OptionIncomeDefinition{}).Income(in); len(got.Gaps) != 1 || got.Gaps[0].Reason != GapNoPair {
		t.Fatalf("unlisted currency must be a gap: %+v", got.Gaps)
	}
	in.Pairs = append(in.Pairs, fxpairs.Pair{
		Pair: "USDCNH", Base: "USD", Quote: "CNH", SecType: "CASH",
		Symbol: "USD", Exchange: "IDEALPRO", Currency: "CNH", Intraday: true,
	})
	got := (OptionIncomeDefinition{}).Income(in)
	if len(got.Gaps) != 0 || got.OpenPremium != "100.0000" {
		t.Fatalf("%+v", got)
	}
}

// OptionOnlyExcludesStockLegs: an assigned put and an exercised covered call are option legs
// whose realized is the option cash only; the stock legs are not an input, so the figures
// equal the option legs by themselves.
func TestOptionOnlyExcludesStockLegs(t *testing.T) {
	t.Parallel()
	put := leg("a:1:1", "USD", "-2", "300.0000", "1.3000", "298.7000", "assigned", "2026-06-01", "2026-06-12", "1.5")
	call := leg("a:2:1", "USD", "-2", "160.0000", "1.3000", "158.7000", "exercised", "2026-06-02", "2026-06-15", "0.8")
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: []compute.LedgerPosition{put, call}, Pairs: fxpairs.Default(), Now: testNow})
	w := got.Windows[0]
	if w.Realized != "457.4000" || w.ClosedPieces != 2 || w.SoldBatches != 2 {
		t.Fatalf("%+v", w)
	}
	if len(got.Months) != 1 || got.Months[0].Realized != "457.4000" {
		t.Fatalf("%+v", got.Months)
	}
}

func TestWindowsByNewYorkDate(t *testing.T) {
	t.Parallel()
	// 2026-07-01 02:00 UTC is still 06-30 in New York
	now := time.Date(2026, 7, 1, 2, 0, 0, 0, time.UTC)
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Now: now})
	if got.Windows[0].From != "2026-06-01" || got.Windows[0].To != "2026-06-30" || got.Windows[1].From != "2026-01-01" {
		t.Fatalf("%+v", got.Windows)
	}
}

func TestBatchCountsOpeningBatches(t *testing.T) {
	t.Parallel()
	a := leg("a:1:1", "USD", "-1", "100.0000", "0.0000", "100.0000", "closed", "2026-06-02", "2026-06-05", "1")
	b := leg("a:1:2", "USD", "-1", "100.0000", "0.0000", "", "open", "2026-06-02", "", "1")
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: []compute.LedgerPosition{a, b}, Now: testNow})
	if w := got.Windows[0]; w.SoldBatches != 1 || w.SoldPremium != "200.0000" {
		t.Fatalf("%+v", w)
	}
}

// The months of the year add up to the YTD window: realized and closed premium, over the same record set.
func TestOptionIncomeDefinitionSingleSource(t *testing.T) {
	t.Parallel()
	ps := []compute.LedgerPosition{
		leg("a:1:1", "USD", "-1", "200.0000", "1.0000", "149.0000", "closed", "2026-05-03", "2026-05-20", "2.00"),
		leg("a:2:1", "USD", "-1", "300.0000", "2.0000", "98.0000", "expired", "2026-06-01", "2026-06-12", "3.00"),
		leg("a:3:1", "USD", "1", "-50.0000", "1.0000", "-51.0000", "closed", "2026-06-02", "2026-06-05", "0.50"),
	}
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: ps, Pairs: fxpairs.Default(), FX: fx("150"), Now: testNow})
	if got.Windows[1].Realized != "196.0000" || got.Windows[1].ClosedPieces != 3 {
		t.Fatalf("ytd %+v", got.Windows[1])
	}
	if len(got.Months) != 2 || got.Months[0].Realized != "149.0000" || got.Months[1].Realized != "47.0000" {
		t.Fatalf("months %+v", got.Months)
	}
	if got.Months[0].ClosedPremium != "199.0000" || got.Months[1].ClosedPremium != "298.0000" || got.Windows[1].ClosedPremium != "497.0000" {
		t.Fatalf("closed premium: months %+v ytd %+v", got.Months, got.Windows[1])
	}
	if got.LastTradeDay != "2026-06-12" {
		t.Fatalf("last trade day %q", got.LastTradeDay)
	}
}

// A closed month has its own closed P/L, and two accounts' pieces add up.
func TestMonthlyClosedPnL(t *testing.T) {
	t.Parallel()
	ps := []compute.LedgerPosition{
		leg("a:1:1", "USD", "-1", "100.0000", "0.0000", "60.0000", "closed", "2026-03-03", "2026-03-20", "1"),
		leg("b:1:1", "USD", "-1", "100.0000", "0.0000", "-10.0000", "closed", "2026-03-04", "2026-03-21", "1"),
	}
	got := (OptionIncomeDefinition{}).Income(IncomeInput{Positions: ps, Pairs: fxpairs.Default(), FX: fx("150"), Now: testNow})
	if len(got.Months) != 1 || got.Months[0].Month != "2026-03" || got.Months[0].Realized != "50.0000" || got.Months[0].Pieces != 2 {
		t.Fatalf("months %+v", got.Months)
	}
}

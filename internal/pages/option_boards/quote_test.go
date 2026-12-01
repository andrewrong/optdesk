package option_boards

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

type fakeOpens struct {
	rows []contracts.OptionOpen
	err  error
	days []contracts.Day
}

func (f *fakeOpens) OptionOpen(_ context.Context, day contracts.Day) ([]contracts.OptionOpen, error) {
	f.days = append(f.days, day)
	return f.rows, f.err
}

// openRows: 11 is an open pull row with a skew, 12 a refresh row, 21 an error row (no usable quote).
func openRows() []contracts.OptionOpen {
	return []contracts.OptionOpen{
		{InstrumentID: 11, Slot: "0945", Status: 1, MarketDataType: 1, Skew: true,
			Bid: new(1.25), Ask: new(1.35), Delta: new(-0.16), IvDecimal: new(0.4), Volume: new(float64(300)),
			EventTs: new(time.Date(2026, 11, 10, 14, 45, 12, 0, time.UTC))},
		{InstrumentID: 12, Slot: openquote.SlotRefresh, Status: 2, MarketDataType: 3, OutsideBand: true,
			Bid: new(0.9), Ask: new(1.1), ReceivedAt: time.Date(2026, 11, 10, 15, 2, 3, 0, time.UTC)},
		{InstrumentID: 21, Slot: "0945", Status: 8, MarketDataType: 1, EventTs: new(time.Date(2026, 11, 10, 14, 45, 0, 0, time.UTC))},
	}
}

func refreshState() RefreshState {
	return RefreshState{Enabled: true, Symbols: []string{"AAA", "BBB"}, Notice: "27 of 31 quotes fresh, 4 from 09:45", Fresh: 27, Total: 31}
}

func stockWithQuotes(t *testing.T, q openquote.OptionOpenReader) (stockPayload, []byte) {
	t.Helper()
	c := stockCfg(stockDay, stockFixture(), "AAPL")
	c.Quotes, c.Refresh = q, refreshState()
	return buildStockPayload(t, c, stockDay)
}

func TestStockPageQuotePerRow(t *testing.T) {
	t.Parallel()
	opens := []contracts.OptionOpen{
		{InstrumentID: 101, Slot: openquote.SlotRefresh, Status: 1, MarketDataType: 2, Skew: true, EventTs: new(time.Date(2026, 11, 10, 15, 0, 0, 0, time.UTC))},
	}
	p, b := stockWithQuotes(t, &fakeOpens{rows: opens})
	wantOpen := quote{AsOf: "23:00:00", DataType: dataTypeOf(2), Source: "refresh", Skew: true}
	wantArchive := quote{AsOf: "close archive, 9 Nov", Source: "close_archive"}
	for _, c := range p.Matrix.Cells {
		w := wantArchive
		if c.Key == "c101" {
			w = wantOpen
		}
		if c.Key == "c103" || c.Key == "c201" {
			w.AsOf = "close archive, 10 Nov"
		}
		if c.Quote.AsOf != w.AsOf || c.Quote.Source != w.Source || c.Quote.Skew != w.Skew || (c.Quote.DataType == nil) != (w.DataType == nil) {
			t.Errorf("cell %s quote = %+v, want %+v", c.Key, c.Quote, w)
		}
	}
	if len(p.Contracts.Rows) != 3 {
		t.Fatalf("contract rows = %d", len(p.Contracts.Rows))
	}
	if p.Refresh.TotalCount != 31 || p.Refresh.FreshCount != 27 {
		t.Fatalf("refresh = %+v", p.Refresh)
	}
	checkGolden(t, "stock_option_page_open", b)
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := compileSchema(t, "page.stock_option_page.v3.json").Validate(v); err != nil {
		t.Fatal(err)
	}
}

func TestStockContractLineShowsRefreshBid(t *testing.T) {
	t.Parallel()
	bid := 9.99
	opens := []contracts.OptionOpen{{InstrumentID: 101, Slot: openquote.SlotRefresh, Status: 1, MarketDataType: 1, Bid: &bid,
		EventTs: new(time.Date(2026, 11, 10, 15, 0, 0, 0, time.UTC))}}
	p, _ := stockWithQuotes(t, &fakeOpens{rows: opens})
	for _, l := range p.Contracts.Rows {
		if l.Quote.Source == "refresh" && l.Cells[2] != "9.99" {
			t.Fatalf("line labelled refresh shows bid %s, want the refresh bid 9.99", l.Cells[2])
		}
	}
}

func TestStockRowsOfAnOpenQuoteShowItsPrices(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	opens := []contracts.OptionOpen{{
		InstrumentID: 101, Slot: "0945", Status: 1, MarketDataType: 1, Bid: f(1.5), Ask: f(1.6), Delta: f(-0.2), IvDecimal: f(0.31),
		ThetaPerCalendarDay: f(-0.03), Gamma: f(0.04), VegaPerVolPoint: f(0.06), Volume: f(77),
		EventTs: new(time.Date(2026, 11, 10, 14, 45, 0, 0, time.UTC)),
	}}
	p, _ := stockWithQuotes(t, &fakeOpens{rows: opens})
	var line contractLine
	for _, l := range p.Contracts.Rows {
		if l.Quote.Source == "open_pull" {
			line = l
		}
	}
	want := []string{"1.5", "1.6", "−0.2", "31%", "−0.0300", "0.0400", "0.0600", "77"}
	for i, w := range want {
		if got := line.Cells[2+i]; got != w {
			t.Errorf("contract cell %d = %q, want %q", 2+i, got, w)
		}
	}
	for _, c := range p.Matrix.Cells {
		switch c.Key {
		case "c101":
			if c.Premium != "Premium 1.5" || c.Delta != "Δ −0.2" || c.Volume != "Volume 77" {
				t.Errorf("open cell = %+v", c)
			}
		case "c102":
			if c.Premium != "Premium 1.20" {
				t.Errorf("close cell premium = %q, want the stored close bid", c.Premium)
			}
		}
	}
}

func TestLiveGreeksFourDecimals(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	opens := []contracts.OptionOpen{{
		InstrumentID: 101, Slot: "0945", Status: 1, MarketDataType: 1, Bid: f(1.5), Ask: f(1.6), Delta: f(-0.2), IvDecimal: f(0.31),
		ThetaPerCalendarDay: f(-0.03), Gamma: f(0.04), VegaPerVolPoint: nil, Volume: f(77),
		EventTs: new(time.Date(2026, 11, 10, 14, 45, 0, 0, time.UTC)),
	}, {
		InstrumentID: 102, Slot: "0945", Status: 1, MarketDataType: 1, Bid: f(1.5), Ask: f(1.6), Delta: f(-0.2), IvDecimal: f(0.31),
		ThetaPerCalendarDay: f(-0.03), Gamma: f(0.04), VegaPerVolPoint: f(0.06), Volume: f(77),
		EventTs: new(time.Date(2026, 11, 10, 14, 45, 0, 0, time.UTC)),
	}}
	p, _ := stockWithQuotes(t, &fakeOpens{rows: opens})
	var vegas []string
	for _, l := range p.Contracts.Rows {
		if l.Quote.Source != "open_pull" {
			continue
		}
		for i, w := range map[int]string{6: "−0.0300", 7: "0.0400", 9: "77"} {
			if l.Cells[i] != w {
				t.Errorf("cell %d = %q, want %q", i, l.Cells[i], w)
			}
		}
		vegas = append(vegas, l.Cells[8])
	}
	slices.Sort(vegas)
	if want := []string{"0.0600", "n/a"}; !slices.Equal(vegas, want) {
		t.Errorf("vega cells of the open rows = %q, want %q", vegas, want)
	}
}

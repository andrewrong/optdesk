package option_boards

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// yenFX answers LatestFxRate with one stored rate, or with none when rate is empty.
type yenFX struct {
	bar.FxRateReader
	rate string
	day  time.Time
}

func (f yenFX) LatestFxRate(_ context.Context, pair string, _ contracts.Day) (contracts.FxRate, bool, error) {
	if f.rate == "" {
		return contracts.FxRate{}, false, nil
	}
	return contracts.FxRate{Pair: pair, Rate: f.rate, RateDay: types.SerializableDate{Time: f.day}}, true, nil
}

// yenStockCfg is the stock page of one yen put: strike 2500, bid 12, multiplier 100, price 2650.
func yenStockCfg(fx bar.FxRateReader) StockConfig {
	row := stockRowOf(101, issuerApple, "2026-11-13", 3, "2500", "ok", new(1), new(1), gatesPass)
	row.BidEod, row.BreakEven = "12", "2488"
	c := stockCfg(stockDay, []store.Candidate{row}, issuerApple)
	c.Currency, c.FX = "JPY", fx
	c.CurrentPrice = func(context.Context, string) (shared.CurrentPrice, bool, error) {
		return shared.CurrentPrice{Price: "2650", At: time.Date(2026, 11, 10, 6, 0, 0, 0, time.UTC)}, true, nil
	}
	return c
}

// TestStockYenShowsUSD: on a yen stock page each yen amount carries its dollar value and the rate with its day is said once.
// covers: A1
func TestStockYenShowsUSD(t *testing.T) {
	t.Parallel()
	p, b := buildStockPayload(t, yenStockCfg(yenFX{rate: "125", day: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)}), stockDay)
	text := string(b)
	for _, want := range []string{
		"Strike ¥2,500 (≈$20.00)",
		"Strike × multiplier ¥250,000 (≈$2,000)",
		"Premium ¥1,200 (≈$9.60)",
		"Last price ¥2,650 (≈$21.20)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("page has no %q", want)
		}
	}
	if p.Notice == nil || strings.Count(*p.Notice, "汇率 USDJPY 125.00，2026-11-09") != 1 {
		t.Errorf("notice = %v, want the rate and its day once", p.Notice)
	}
}

// TestStockYenNoFX: with no stored rate the yen amounts stay in yen with no dollar value and the page says the rate is missing.
// covers: A3
func TestStockYenNoFX(t *testing.T) {
	t.Parallel()
	p, b := buildStockPayload(t, yenStockCfg(yenFX{}), stockDay)
	text := string(b)
	if strings.Contains(text, "≈$") {
		t.Errorf("page has a dollar value without a rate")
	}
	if !strings.Contains(text, "Strike × multiplier ¥250,000") {
		t.Errorf("page lost its yen amounts")
	}
	if p.Notice == nil || !strings.Contains(*p.Notice, "没有可用的 USDJPY 汇率") {
		t.Errorf("notice = %v, want the missing-rate note", p.Notice)
	}
}

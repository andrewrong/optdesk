package option_tracking_page

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute/trackapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// yenFX answers LatestFxRate with one stored rate, or with none when rate is empty.
type yenFX struct {
	bar.FxRateReader
	rate string
}

func (f yenFX) LatestFxRate(_ context.Context, pair string, _ contracts.Day) (contracts.FxRate, bool, error) {
	if f.rate == "" {
		return contracts.FxRate{}, false, nil
	}
	return contracts.FxRate{Pair: pair, Rate: f.rate, RateDay: types.SerializableDate{Time: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)}}, true, nil
}

func yenTrackingPage(t *testing.T, fx bar.FxRateReader) string {
	t.Helper()
	o := sampleOpen("p1")
	o.Currency, o.PremiumIncome = "JPY", "12500"
	c := cfgFor(map[string]trackapi.TrackResult{"main": {Open: []opt{o}}}, "main")
	c.FX = fx
	return string(buildRaw(t, c))
}

// TestYenShowsUSDTracking: a yen amount of the tracking page carries its dollar value and the rate and its day are in the notes.
// covers: A2
func TestYenShowsUSDTracking(t *testing.T) {
	t.Parallel()
	text := yenTrackingPage(t, yenFX{rate: "125"})
	if !strings.Contains(text, "¥12,500.00 (≈$100)") {
		t.Errorf("page has no dollar value beside the yen premium: %s", text)
	}
	if strings.Count(text, "汇率 USDJPY 125.00，2026-11-09") != 1 {
		t.Errorf("page does not say the rate and its day once")
	}
}

// TestYenShowsUSDTrackingNoFX: with no stored rate the page has no dollar value and says the rate is missing.
// covers: A3
func TestYenShowsUSDTrackingNoFX(t *testing.T) {
	t.Parallel()
	text := yenTrackingPage(t, yenFX{})
	if strings.Contains(text, "≈$") || !strings.Contains(text, "没有可用的 USDJPY 汇率") {
		t.Errorf("want the missing-rate note and no dollar value: %s", text)
	}
}

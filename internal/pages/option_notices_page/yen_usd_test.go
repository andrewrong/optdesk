package option_notices_page

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute"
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
	return contracts.FxRate{Pair: pair, Rate: f.rate, RateDay: types.SerializableDate{Time: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}}, true, nil
}

func yenNoticesPage(t *testing.T, fx bar.FxRateReader) string {
	t.Helper()
	rule := &fakeRule{result: compute.NoticeResult{
		Notices:    []compute.Notice{cashShortNotice("JPY", "-1200000")},
		CashByDate: []compute.CashDay{{Day: "2026-11-13", Currency: "JPY", Amount: "1250000"}},
	}}
	c := testConfig(oneCapture(), rule)
	c.FX = fx
	b, err := Build(context.Background(), c, nil, buildDay, time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestYenShowsUSDNotices: yen amounts of the notices page carry their dollar value and the rate with its day is said once.
// covers: A2
func TestYenShowsUSDNotices(t *testing.T) {
	t.Parallel()
	text := yenNoticesPage(t, yenFX{rate: "125"})
	for _, want := range []string{"¥1,250,000.00 (≈$10,000)", "-¥1,200,000 (≈-$9,600)"} {
		if !strings.Contains(text, want) {
			t.Errorf("page has no %q", want)
		}
	}
	if strings.Count(text, "汇率 USDJPY 125.00，2026-11-06") != 1 {
		t.Errorf("page does not say the rate and its day once")
	}
}

// TestYenShowsUSDNoticesNoFX: with no stored rate the page has no dollar value and says the rate is missing.
// covers: A3
func TestYenShowsUSDNoticesNoFX(t *testing.T) {
	t.Parallel()
	text := yenNoticesPage(t, yenFX{})
	if strings.Contains(text, "≈$") || !strings.Contains(text, "没有可用的 USDJPY 汇率") {
		t.Errorf("want the missing-rate note and no dollar value: %s", text)
	}
}

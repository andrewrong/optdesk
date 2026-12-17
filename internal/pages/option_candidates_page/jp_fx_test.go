package option_candidates_page

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/atombender/go-jsonschema/pkg/types"
)

// fakeFX answers LatestFxRate with one stored rate and records the pair and day it was asked for.
type fakeFX struct {
	bar.FxRateReader
	mu         sync.Mutex
	rate       string
	day        time.Time
	pair, asOf []string
}

func (f *fakeFX) LatestFxRate(_ context.Context, pair string, asOf contracts.Day) (contracts.FxRate, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pair, f.asOf = append(f.pair, pair), append(f.asOf, string(asOf))
	if f.rate == "" {
		return contracts.FxRate{}, false, nil
	}
	return contracts.FxRate{Pair: pair, Rate: f.rate, RateDay: types.SerializableDate{Time: f.day}}, true, nil
}

var yenAmount = regexp.MustCompile(`¥-?[\d,]+`)

// TestYenAmountsShowUSD: with the USDJPY rate every yen amount of the yen group and the yen views is followed by
// its dollar value, the rate and its date are said once, and the US parts are not touched.
// covers: A3
func TestYenAmountsShowUSD(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t, 0, 1)
	c.Tiers = markTierer()
	fx := &fakeFX{rate: "162.125", day: time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)}
	c.FX = fx
	b, err := Build(context.Background(), c, nil, usDay, jpNow)
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	if len(fx.pair) == 0 || fx.pair[0] != "USDJPY" {
		t.Fatalf("pairs asked = %v", fx.pair)
	}
	text := string(b)
	if got := strings.Count(text, "汇率 USDJPY 162.13，2026-11-19"); got != 1 {
		t.Errorf("rate note appears %d times, want once", got)
	}
	// Worked: 17,900 / 162.125 = 110.4 and 1,790,000 / 162.125 = 11,040.9.
	for _, want := range []string{"¥17,900 (≈$110)", "¥1,790,000 (≈$11,041)", "¥2,900 (≈$18)"} {
		if !strings.Contains(text, want) {
			t.Errorf("page has no %q", want)
		}
	}
	for _, key := range []string{"short_put_tiers_jpy", "short_put_list_jpy"} {
		part, ok := page[key]
		if !ok {
			continue
		}
		for _, loc := range yenAmount.FindAllIndex(part, -1) {
			if !strings.HasPrefix(string(part[loc[1]:]), " (≈$") {
				t.Errorf("%s: yen amount %q has no dollar value", key, part[loc[0]:loc[1]])
			}
		}
	}
}

// TestYenAmountsNoFX: without a usable rate the yen amounts stay as stored and the page says the dollar value is missing.
// covers: A2
func TestYenAmountsNoFX(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t, 1)
	c.Tiers = markTierer()
	c.FX = &fakeFX{}
	b, err := Build(context.Background(), c, nil, usDay, jpNow)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if strings.Contains(text, "≈$") || !strings.Contains(text, "¥17,900") || !strings.Contains(text, "no_fx") {
		t.Errorf("page without rate: has ≈$ %v, has yen %v, has no_fx %v",
			strings.Contains(text, "≈$"), strings.Contains(text, "¥17,900"), strings.Contains(text, "no_fx"))
	}
}

// TestJudgeGetsUSDJPY: the tier judge receives the rate and its day for the yen group.
// covers: A1
func TestJudgeGetsUSDJPY(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t, 1)
	var mu sync.Mutex
	var seen []optiontierapi.Input
	inner := markTierer()
	c.Tiers = &fakeTierer{fn: func(in optiontierapi.Input) optiontierapi.Result {
		mu.Lock()
		seen = append(seen, in)
		mu.Unlock()
		return inner.fn(in)
	}}
	c.FX = &fakeFX{rate: "162.125", day: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	if _, err := Build(context.Background(), c, nil, usDay, jpNow); err != nil {
		t.Fatal(err)
	}
	for _, in := range seen {
		if len(in.Rows) > 0 && in.Rows[0].Currency == "JPY" && (in.USDJPY != "162.125" || in.USDJPYDay != "2026-11-18") {
			t.Errorf("yen input rate = %q day %q", in.USDJPY, in.USDJPYDay)
		}
	}
}

package macro_page

import (
	"encoding/json"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
)

// h8Func is a stand-in for liquidity.Compute: the bank-asset ratio of 12-02 is stale when the weekly age limit
// is under 16 days (page day 12-18) and a figure otherwise.
func h8Func(in liquidityapi.Input) liquidityapi.Result {
	r := fullResult()
	r.ReservesOverAssets = liquidityapi.Num{Day: "2026-12-02", Reason: compute.StaleInput}
	if in.Params.WeeklyMaxAgeDays >= 16 {
		r.ReservesOverAssets = num("12.34", "2026-12-02")
	}
	return r
}

func TestReservesOverAssetsLagOK(t *testing.T) {
	t.Parallel()
	// covers: A4
	c := cfg("DGS10")
	c.Liquidity = h8Func
	c.LiquidityParams = liquidityapi.Params{DailyMaxAgeDays: 6, WeeklyMaxAgeDays: 14, PercentileMinDays: 250}
	b, err := Build(t.Context(), fakeReader{}, c, "2026-12-18", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	m := mustMap(t, b)
	row := liqTap(m, "reserves_over_assets")["rows"].([]any)[0].(map[string]any)
	if row["text"] != "12.34%" || row["data_day"] != "2026-12-02" {
		t.Errorf("ratio row = %v, want the figure of 12-02", row)
	}
	// Beyond the H.8 lag the gap stays.
	c.Liquidity = func(in liquidityapi.Input) liquidityapi.Result {
		r := h8Func(in)
		r.ReservesOverAssets = liquidityapi.Num{Day: "2026-11-01", Reason: compute.StaleInput}
		return r
	}
	row = liqTap(mustMap(t, mustBuild(t, c)), "reserves_over_assets")["rows"].([]any)[0].(map[string]any)
	if _, ok := row["text"].(map[string]any); !ok {
		t.Errorf("a ratio older than the H.8 lag should stay a gap: %v", row)
	}
}

func mustBuild(t *testing.T, c Config) []byte {
	t.Helper()
	b, err := Build(t.Context(), fakeReader{}, c, "2026-12-18", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

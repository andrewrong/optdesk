package macro_page

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

func tightnessSummary(t *testing.T, sofrDay contracts.Day, spreadDay contracts.Day) string {
	t.Helper()
	res := fullResult()
	res.SOFR = num("3.92", sofrDay)
	c := liqConfig(res)
	st := okState()
	st.Evidence[0].Day = spreadDay
	v := LiquidityViews{Flow: okFlow(), State: st}
	c.Views = func(context.Context, store.SeriesReader, contracts.Day) LiquidityViews { return v }
	b, err := Build(t.Context(), fakeReader{}, c, "2026-12-18", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var views []map[string]any
	for _, x := range liqBlock(m)["views"].([]any) {
		views = append(views, x.(map[string]any))
	}
	s, _ := viewOf(views, "tightness")["summary"].(string)
	return s
}

func TestTightnessNamesEvalDay(t *testing.T) {
	t.Parallel()
	// covers: A3
	got := tightnessSummary(t, "2026-12-16", "2026-12-10")
	want := "\u6309 12-10 \u5224\u5b9a\uff1b12-11 \u81f3 12-16 \u4e3a\u7a0e\u65e5/\u7ed3\u7b97\u65e5\u9644\u8fd1\uff0c\u6309\u5b63\u8282\u6027\u6392\u9664"
	if !strings.Contains(got, want) {
		t.Errorf("summary = %q, want it to contain %q", got, want)
	}
	if same := tightnessSummary(t, "2026-12-10", "2026-12-10"); strings.Contains(same, "\u5224\u5b9a") {
		t.Errorf("no note when the evaluation day is the latest day: %q", same)
	}
}

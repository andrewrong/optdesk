package macro_page

import (
	"strings"
	"testing"
)

func TestLevelViewWithInputs(t *testing.T) {
	t.Parallel()
	// covers: A5
	f := okFlow()
	f.Levels.BankAssetsOK = false
	f.Levels.ReservesOverAssetsOK = false
	level := viewOf(buildViews(t, LiquidityViews{Flow: f, State: okState()}), "level")
	text, ok := level["text"].(string)
	if !ok {
		t.Fatalf("level view is a gap although reserves and reverse repo are present: %v", level["text"])
	}
	if !strings.Contains(text, "2.95\u4e07\u4ebf\u7f8e\u5143") || !strings.Contains(text, "3\u4ebf\u7f8e\u5143") {
		t.Errorf("level text lacks the balances: %q", text)
	}
	if got := rowTexts(level, "label"); len(got) != 3 {
		t.Errorf("rows = %v, want reserves, reverse repo and a ratio row", got)
	}
	f.Levels.ONRRPOK = false
	if g, ok := viewOf(buildViews(t, LiquidityViews{Flow: f, State: okState()}), "level")["text"].(map[string]any); !ok || g["reason"] != "missing_input" {
		t.Errorf("without reserves-side inputs the view stays a gap: %v", g)
	}
}

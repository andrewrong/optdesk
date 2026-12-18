package macro_page

import (
	"strings"
	"testing"
)

func rowByLabel(v map[string]any, label string) map[string]any {
	for _, r := range v["rows"].([]any) {
		if m := r.(map[string]any); m["label"] == label {
			return m
		}
	}
	return nil
}

func TestDrainShowsRRPRow(t *testing.T) {
	t.Parallel()
	// covers: A1
	drain := viewOf(buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()}), "drain")
	rrp := rowByLabel(drain, "\u9694\u591c\u9006\u56de\u8d2d(\u56fd\u5185)")
	if rrp == nil || rrp["text"] != "+40\u4ebf\u7f8e\u5143" {
		t.Fatalf("rrp row = %v; rows = %v", rrp, rowTexts(drain, "label"))
	}
	res := rowByLabel(drain, "\u6b8b\u5dee")
	if res == nil || res["text"] != "-120\u4ebf\u7f8e\u5143" {
		t.Fatalf("residual row = %v; rows = %v", res, rowTexts(drain, "label"))
	}
	if rowByLabel(drain, "\u5176\u4ed6/\u6b8b\u5dee") != nil {
		t.Errorf("merged row still present: %v", rowTexts(drain, "label"))
	}
	f := okFlow()
	f.Reliable = false
	drain = viewOf(buildViews(t, LiquidityViews{Flow: f, State: okState()}), "drain")
	if got := rowByLabel(drain, "\u6b8b\u5dee")["text"].(string); !strings.Contains(got, "\u62c6\u5206\u4e0d\u53ef\u9760") {
		t.Errorf("unreliable residual text = %q", got)
	}
}

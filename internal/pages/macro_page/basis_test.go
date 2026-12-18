package macro_page

import (
	"strings"
	"testing"
)

func TestReservesBasisLabelled(t *testing.T) {
	t.Parallel()
	// covers: A2
	m := liqBuild(t, liqConfig(fullResult()))
	line, _ := liqLine(m, 0)["sentence"].(string)
	if !strings.Contains(line, "\u5468\u5747(WRESBAL)") {
		t.Errorf("reserves line lacks the weekly-average basis: %q", line)
	}
	drain := viewOf(buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()}), "drain")
	head, _ := drain["headline"].(string)
	if !strings.Contains(head, "\u5468\u4e09\u65f6\u70b9(WRBWFRBL)") {
		t.Errorf("drain headline lacks the Wednesday basis: %q", head)
	}
}

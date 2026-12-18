package option_candidates_page

import (
	"strings"
	"testing"
)

// After R-287 the funds of a yen row are checked in dollars at USDJPY; the hints say so and no longer
// say that the funds check is treated as passed.
// covers: A3
func TestJPYHintsAfterFX(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"no_jpy_funds", "no_jpy_rate"} {
		hint := markHints[code]
		if code == "no_jpy_funds" && !strings.Contains(hint, "USDJPY") {
			t.Errorf("%s hint %q does not name USDJPY", code, hint)
		}
		if strings.Contains(hint, "按通过处理") {
			t.Errorf("%s hint %q still says the check is treated as passed", code, hint)
		}
		if _, listed := keptLabels[code]; listed && code == "no_jpy_rate" {
			t.Errorf("no_jpy_rate is listed among the kept reasons")
		}
	}
	if h := markHints["no_jpy_rate"]; !strings.Contains(h, "信息") {
		t.Errorf("no_jpy_rate hint %q does not say it is shown as information", h)
	}
}

package liquidity_page

import (
	"slices"
	"strings"
	"testing"
)

// covers: A3
func TestB2HasAllWindowsWithFixedReference(t *testing.T) {
	t.Parallel()
	b2 := buildRich(t).set(t, "b2")
	if strings.Contains(b2.Title, "104") || b2.Title != "准备金周变动" {
		t.Errorf("b2 title = %q, want 准备金周变动", b2.Title)
	}
	if b2.DefaultWindow != "2y" {
		t.Errorf("b2 default window = %q", b2.DefaultWindow)
	}
	var ref float64
	for _, w := range allWindows {
		c, ok := b2.Windows[w]
		if !ok {
			t.Fatalf("b2 has no window %s", w)
		}
		if len(c.RefLines) != 2 || c.RefLines[0].Value <= 0 || c.RefLines[1].Value != -c.RefLines[0].Value {
			t.Fatalf("b2 %s ref lines = %+v", w, c.RefLines)
		}
		if ref == 0 {
			ref = c.RefLines[0].Value
		}
		if c.RefLines[0].Value != ref {
			t.Errorf("b2 %s dashed line = %v, other windows %v", w, c.RefLines[0].Value, ref)
		}
		if !strings.Contains(c.RefLines[0].Label, "过去 5 年里 85% 的周在") {
			t.Errorf("b2 %s dashed label = %q", w, c.RefLines[0].Label)
		}
		if strings.Contains(c.Summary, "104 周") {
			t.Errorf("b2 %s note holds 104 周: %q", w, c.Summary)
		}
		longer := w == "5y" || w == "all"
		if longer && len(c.Shade) != 0 {
			t.Errorf("b2 %s has %d grey bars, want none", w, len(c.Shade))
		}
		if !longer && !slices.Contains(c.Shade, shadeDoc{Day: fxWed, Kind: "tax_day"}) {
			t.Errorf("b2 %s lacks the grey bar of the tax-day week %s", w, fxWed)
		}
	}
}

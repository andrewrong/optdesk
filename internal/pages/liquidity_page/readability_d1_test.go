package liquidity_page

import (
	"strings"
	"testing"
)

// The fixture stores the high-yield spread from 2023-12-01 and the Baa spread from 2000-01-03; the page day
// is 2026-12-17, so the 3-year cut would start on 2023-12-17.
// covers: A5
func TestD1StatesHighYieldGap(t *testing.T) {
	t.Parallel()
	d1 := buildRich(t).set(t, "d1")
	for _, w := range []string{"1y", "2y"} {
		if g := d1.Windows[w].Gaps; len(g) != 0 {
			t.Errorf("d1 %s starts after the first high-yield day and has gaps %+v", w, g)
		}
	}
	for w, from := range map[string]string{"5y": "2021-12-17", "all": "2000-01-03"} {
		g := d1.Windows[w].Gaps
		if len(g) != 1 || g[0].From != from || g[0].To != "2023-12-01" {
			t.Fatalf("d1 %s gaps = %+v, want %s to 2023-12-01", w, g, from)
		}
		for _, s := range []string{"没有高收益债数据", "2023-12-01"} {
			if !strings.Contains(g[0].Label, s) {
				t.Errorf("d1 %s gap label %q lacks %q", w, g[0].Label, s)
			}
		}
	}
	_, d := buildFixture(t)
	hy := d.chart(t, "q4", "d1", "all").points("hy")
	if len(hy) == 0 || hy[0][0] != "2023-12-01" {
		t.Fatalf("d1 all hy starts %v, want 2023-12-01: data older than 3 years must stay", hy[:1])
	}
}

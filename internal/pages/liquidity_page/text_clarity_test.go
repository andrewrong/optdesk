package liquidity_page

import (
	"strings"
	"testing"
)

// covers: A1
func TestTextDateShowsOtherYear(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	for _, q := range d.Questions {
		if q.ID != "q5" {
			continue
		}
		// the page day is 2026-12-17: the window runs to 2027-01-14.
		if !strings.Contains(q.Summary, "2027年1月14日") {
			t.Errorf("q5 summary lacks the year of a day in 2027: %q", q.Summary)
		}
		if strings.Contains(q.Summary, "2026年") || !strings.Contains(q.Summary, "12月18日") {
			t.Errorf("q5 summary writes a year for a day of the page year: %q", q.Summary)
		}
		return
	}
	t.Fatal("no q5")
}

// covers: A2
func TestChartNotesNameTheShapes(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	a1 := d.chart(t, "q1", "a1", "1y").Summary
	if !strings.Contains(a1, "灰色区域是隔夜逆回购") {
		t.Errorf("a1 note does not call the overnight reverse repo the grey area: %q", a1)
	}
	c := d.chart(t, "q3", "c", "1y").Summary
	if !strings.Contains(c, "下方柱子是常备回购") {
		t.Errorf("c note does not call the standing repo the bars below: %q", c)
	}
}

// covers: A3
func TestMarkerTextsAreShort(t *testing.T) {
	t.Parallel()
	_, d := buildFixture(t)
	for _, q := range d.Questions {
		for _, c := range q.Charts {
			for w, ch := range c.Windows {
				for _, m := range ch.Markers {
					if strings.Contains(m.Text, "窗口内") {
						t.Errorf("%s/%s/%s marker %q holds 窗口内", q.ID, c.ID, w, m.Text)
					}
				}
			}
		}
	}
	has := func(chart chartDoc, want string) {
		t.Helper()
		for _, m := range chart.Markers {
			if m.Text == want {
				return
			}
		}
		t.Errorf("markers lack %q: %+v", want, chart.Markers)
	}
	has(d.chart(t, "q3", "c", "all"), "最高 15 bp（2026-09-30）")
	has(d.chart(t, "q4", "d1", "1y"), "Baa 最高 2.99%（2026-01-23）")
	has(d.chart(t, "q1", "a1", "1y"), "最新准备金 29,195 亿美元")
}

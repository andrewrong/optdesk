package liquidity_page

import (
	"strings"
	"testing"
)

// covers: A2
func TestA2ReferenceRanges(t *testing.T) {
	t.Parallel()
	p := buildRich(t)
	want := []struct {
		kind     string
		from, to float64
	}{
		{"scarce", 7, 8}, {"tight", 8, 10}, {"ample", 10, 12}, {"transition", 12, 13}, {"abundant", 13, 16},
	}
	for _, w := range allWindows {
		c := p.set(t, "a2").Windows[w]
		if len(c.Bands) != len(want) {
			t.Fatalf("a2 %s bands = %+v, want 5", w, c.Bands)
		}
		for _, x := range want {
			found := false
			for _, b := range c.Bands {
				if b.Kind != x.kind {
					continue
				}
				found = true
				if b.From != x.from || b.To != x.to || b.Label == "" {
					t.Errorf("a2 %s band %s = %+v, want %v to %v with a label", w, x.kind, b, x.from, x.to)
				}
				if x.kind == "scarce" && (!strings.Contains(b.Label, "2019") || !strings.Contains(b.Label, "7.9%")) {
					t.Errorf("a2 %s lowest band label %q lacks the 2019-09-18 share 7.9%%", w, b.Label)
				}
			}
			if !found {
				t.Errorf("a2 %s lacks band %s", w, x.kind)
			}
		}
		for _, s := range []string{"Staff Report 1019", "估计值"} {
			if !strings.Contains(c.Summary, s) {
				t.Errorf("a2 %s note lacks %q: %q", w, s, c.Summary)
			}
		}
	}
	if s := p.summary("q1"); !strings.Contains(s, "够用") {
		t.Errorf("q1 summary %q does not say the latest share, 11.4%%, is in the 够用 range", s)
	}
}

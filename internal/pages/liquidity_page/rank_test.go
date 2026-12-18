package liquidity_page

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// weekly builds Wednesday points from the first Wednesday on, one per week, whose absolute week-to-week
// changes are the given steps (all upward).
func weekly(start string, steps ...float64) compute.Series {
	d := date(start).Time
	v := 1000.0
	s := compute.Series{{Day: dayOf(d), Value: v}}
	for _, st := range steps {
		d = d.AddDate(0, 0, 7)
		v += st
		s = append(s, compute.Point{Day: dayOf(d), Value: v})
	}
	return s
}

// covers: A3
func TestWeeklyChangeRank(t *testing.T) {
	t.Parallel()
	// A change of 9999 in 2018 is outside the five years before 2026-12-16 and must not count.
	old := weekly("2018-01-03", 9999)
	recent := weekly("2022-01-05", 10, -20, 30, 40, 50) // |changes| 10 20 30 40 50
	cur := compute.Series{{Day: "2026-12-09", Value: 5000}, {Day: "2026-12-16", Value: 5025}}
	all := append(append(append(compute.Series{}, old...), recent...), cur...)
	r, ok := weeklyRank(all, "2026-12-16", 5)
	if !ok {
		t.Fatal("rank not available")
	}
	// The week's change is 25: 30, 40 and 50 are larger, of 5 earlier weekly changes in the window.
	if r.Change != 25 || r.Larger != 3 || r.Weeks != 5 || r.Share != 0.6 {
		t.Fatalf("rank = %+v, want change 25, 3 of 5 larger, share 0.6", r)
	}
	s := r.Sentence()
	for _, want := range []string{"过去 5 年", "60%", "WRBWFRBL", "2026-12-16", "25 亿美元"} {
		if !strings.Contains(s, want) {
			t.Fatalf("sentence %q lacks %q", s, want)
		}
	}
}

func TestWeeklyChangeRankNeedsHistory(t *testing.T) {
	t.Parallel()
	if _, ok := weeklyRank(weekly("2026-11-04", 5), "2026-11-11", 5); ok {
		t.Fatal("one earlier change is too little for a share")
	}
}

package volpg

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

var fredFirst = []vol.Source{vol.SourceFred, vol.SourceIBKR}

func day(s string) contracts.Day { return contracts.Day(s) }

func find(t *testing.T, pts []vol.Point, d string) vol.Point {
	t.Helper()
	for _, p := range pts {
		if p.Day == day(d) {
			return p
		}
	}
	t.Fatalf("no point for %s in %+v", d, pts)
	return vol.Point{}
}

// covers: A3
func TestVolPickFallsBackPerDay(t *testing.T) {
	t.Parallel()
	by := map[vol.Source]map[contracts.Day]float64{
		vol.SourceFred: {day("2026-12-01"): 20, day("2026-12-03"): 22},
		vol.SourceIBKR: {day("2026-12-01"): 20, day("2026-12-02"): 21, day("2026-12-03"): 22},
	}
	pts := Pick(fredFirst, by)
	if len(pts) != 3 {
		t.Fatalf("points = %+v, want 3 days", pts)
	}
	if p := find(t, pts, "2026-12-02"); p.Source != vol.SourceIBKR || p.Value != 21 {
		t.Errorf("12-02 = %+v, want ibkr 21", p)
	}
	if p := find(t, pts, "2026-12-01"); p.Source != vol.SourceFred {
		t.Errorf("12-01 = %+v, want fred", p)
	}
	if pts[0].Day != day("2026-12-01") || pts[2].Day != day("2026-12-03") {
		t.Errorf("not ascending: %+v", pts)
	}
}

// covers: A4
func TestVolPickUsesOtherWhenPreferredStale(t *testing.T) {
	t.Parallel()
	by := map[vol.Source]map[contracts.Day]float64{
		vol.SourceFred: {day("2026-12-01"): 20, day("2026-12-02"): 21},
		vol.SourceIBKR: {day("2026-12-01"): 20, day("2026-12-02"): 21, day("2026-12-03"): 25},
	}
	pts := Pick(fredFirst, by)
	if p := find(t, pts, "2026-12-03"); p.Source != vol.SourceIBKR || p.Value != 25 {
		t.Errorf("12-03 = %+v, want ibkr 25", p)
	}
	for _, d := range []string{"2026-12-01", "2026-12-02"} {
		if p := find(t, pts, d); p.Source != vol.SourceIBKR {
			t.Errorf("%s source = %s, want ibkr because fred is staler", d, p.Source)
		}
	}
	swapped := []vol.Source{vol.SourceIBKR, vol.SourceFred}
	by[vol.SourceIBKR] = map[contracts.Day]float64{day("2026-12-01"): 20}
	if p := find(t, Pick(swapped, by), "2026-12-02"); p.Source != vol.SourceFred {
		t.Errorf("swapped order, stale ibkr: 12-02 = %+v, want fred", p)
	}
}

// covers: A5
func TestVolPickKeepsPreferredOnDivergence(t *testing.T) {
	t.Parallel()
	by := map[vol.Source]map[contracts.Day]float64{
		vol.SourceFred: {day("2026-12-01"): 20, day("2026-12-02"): 20, day("2026-12-03"): 20},
		vol.SourceIBKR: {day("2026-12-01"): 20.2, day("2026-12-02"): 20.05, day("2026-12-03"): 19.8},
	}
	pts := Pick(fredFirst, by)
	// 20 vs 20.2 is 1%: diverged, the preferred value stays.
	if p := find(t, pts, "2026-12-01"); !p.Diverged || p.Source != vol.SourceFred || p.Value != 20 {
		t.Errorf("12-01 = %+v, want fred 20 diverged", p)
	}
	// 20 vs 20.05 is 0.25%: within the tolerance.
	if p := find(t, pts, "2026-12-02"); p.Diverged {
		t.Errorf("12-02 = %+v, want not diverged", p)
	}
	if p := find(t, pts, "2026-12-03"); !p.Diverged || p.Value != 20 {
		t.Errorf("12-03 = %+v, want diverged keeping 20", p)
	}
}

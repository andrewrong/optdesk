package macro_page

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

type fakeGaps struct {
	gaps []completeness.Gap
	ok   bool
}

func (f fakeGaps) Dataset(context.Context, string, completeness.ObservationDay, completeness.ObservationDay) (gapview.Result, bool, error) {
	return gapview.Result{Gaps: f.gaps}, f.ok, nil
}

func overdue(subject, day string) completeness.Gap {
	return completeness.Gap{Key: completeness.Key{Dataset: seriesDataset, Subject: subject, Day: completeness.ObservationDay(day)}, State: completeness.GapOverdue}
}

func TestStaleFromGapDefinition(t *testing.T) {
	t.Parallel()
	pending := overdue("DGS10", "2026-11-05")
	pending.State = completeness.GapPending
	cases := []struct {
		name       string
		gaps       fakeGaps
		wantLate   bool
		wantBanner bool
	}{
		{"overdue observation after the latest value", fakeGaps{gaps: []completeness.Gap{overdue("DGS10", "2026-11-05")}, ok: true}, true, true},
		{"overdue gap of another series", fakeGaps{gaps: []completeness.Gap{overdue("DGS2", "2026-11-05")}, ok: true}, false, false},
		{"overdue gap before the latest value", fakeGaps{gaps: []completeness.Gap{overdue("DGS10", "2026-10-01")}, ok: true}, false, false},
		{"pending is not stale", fakeGaps{gaps: []completeness.Gap{pending}, ok: true}, false, false},
		{"no contract judges nothing", fakeGaps{gaps: []completeness.Gap{overdue("DGS10", "2026-11-05")}}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := fakeReader{points: map[string][]contracts.SeriesPoint{"DGS10": {pt(t, "2026-11-03", "2026-11-03", "percent", f64(1))}}}
			c := cfg("DGS10")
			c.Gaps = tc.gaps
			m := build(t, r, c, "2026-11-20")
			ind := indicator(m, 0)
			if got := ind["status"] == "late"; got != tc.wantLate {
				t.Fatalf("row status %v, want late=%v", ind["status"], tc.wantLate)
			}
			text := m["stale"].(map[string]any)["text"].(string)
			if got := strings.Contains(text, "\u8fdf\u5230"); got != tc.wantBanner {
				t.Fatalf("banner %q, want late=%v", text, tc.wantBanner)
			}
		})
	}
}

type failingGaps struct{ err error }

func (f failingGaps) Dataset(context.Context, string, completeness.ObservationDay, completeness.ObservationDay) (gapview.Result, bool, error) {
	return gapview.Result{}, true, f.err
}

// covers: A2
func TestMacroPageGapReadErrorStillBuilds(t *testing.T) {
	t.Parallel()
	r := fakeReader{points: map[string][]contracts.SeriesPoint{"DGS10": {pt(t, "2026-11-03", "2026-11-03", "percent", f64(1))}}}
	c := cfg("DGS10")
	c.Gaps = failingGaps{err: errors.New("permission denied for schema ops")}
	m := build(t, r, c, "2026-11-20")
	if ind := indicator(m, 0); ind["status"] == "late" {
		t.Fatalf("row status %v, want not judged stale", ind["status"])
	}
	found := false
	for _, text := range gapTexts(m) {
		if strings.Contains(text, "gap") && strings.Contains(text, "permission denied") {
			found = true
		}
	}
	if !found {
		t.Fatalf("gaps %v, want one naming the gap read failure", gapTexts(m))
	}
}

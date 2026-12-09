package datacheck

import (
	"context"
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

// covers: A4
func TestCaptureGapReportsMissedWindowAndPartial(t *testing.T) {
	t.Parallel()
	cells := []coverage.Cell{
		// 65 of 70 keys have usable rows but were not finished.
		{Dataset: "obs.option_open.jp", Day: "2026-11-25", Keys: 70, OK: 5, Partial: 65},
		// two slots passed before they were asked for; the third no_value is the source's own answer.
		{Dataset: "obs.quote_snapshot", Day: "2026-11-25", Keys: 4, OK: 1, NoValue: 3, MissedKeys: []string{"0945", "1230"}},
		// no_value only (holiday, nothing to report): silent.
		{Dataset: "obs.earnings_date", Day: "2026-11-25", Keys: 2, NoValue: 2},
		// a missed slot on a day outside the window is not judged.
		{Dataset: "obs.quote_snapshot", Day: "2026-10-01", Keys: 1, NoValue: 1, MissedKeys: []string{"0945"}},
	}
	got, err := ruleCaptureGap(context.Background(), gapInput(&gapCov{cells: cells}, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := []finding.Finding{
		{
			Rule: finding.RuleCaptureGap, Dataset: "obs.option_open.jp", Day: "2026-11-25", Severity: finding.SeverityWarn,
			Evidence: []finding.Count{{Name: "keys", N: 70}, {Name: "missing", N: 0}, {Name: "expired", N: 0}, {Name: "partial", N: 65}},
		},
		{
			Rule: finding.RuleCaptureGap, Dataset: "obs.quote_snapshot", Day: "2026-11-25", Subject: "0945", Severity: finding.SeverityWarn,
			Evidence: []finding.Count{{Name: "missed_window", N: 1}},
		},
		{
			Rule: finding.RuleCaptureGap, Dataset: "obs.quote_snapshot", Day: "2026-11-25", Subject: "1230", Severity: finding.SeverityWarn,
			Evidence: []finding.Count{{Name: "missed_window", N: 1}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

package data_health_page

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/gapviewstore"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

func TestPageGapsMatchGapFunc(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ct := completeness.Contract{
		Dataset: "obs.a", Currency: completeness.USD, Scope: completeness.ScopeAccount, Zone: completeness.ZoneStorage,
		Class: completeness.ClassFREDDaily, Fetch: completeness.Fetch{Source: "fred", Backfillable: true},
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily,
			Start: "2026-02-02", Subjects: []completeness.Subject{{ID: "DFF", Start: "2026-02-02"}}},
	}
	st := observationmem.NewMemory(nil)
	var rows []completeness.Stored
	for _, d := range []string{"2026-02-02", "2026-02-03", "2026-02-09", "2026-03-09", "2026-03-10"} {
		rows = append(rows, completeness.Stored{Key: completeness.Key{Dataset: "obs.a", Subject: "DFF", Day: completeness.ObservationDay(d)},
			Source: "fred", FetchedAt: time.Date(2026, 3, 10, 1, 0, 0, 0, time.UTC), Status: completeness.StatusOK, Value: "1"})
	}
	if err := st.WriteRaw(ctx, rows); err != nil {
		t.Fatal(err)
	}
	stored, err := st.View(ctx, "obs.a", "", "2026-02-02", "2026-03-10")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, g := range completeness.Gaps(ct, "2026-03-10", stored) {
		want[string(g.Key.Day)] = true
	}
	// The ledger says every day is ok: it must change nothing.
	r := &fakeReader{sessions: weekdays("XNYS"), cells: []coverage.Cell{}}
	for _, s := range r.sessions {
		r.cells = append(r.cells, coverage.Cell{Day: s.Day, Dataset: "obs.a", Keys: 1, OK: 1, MissingKeys: []string{}})
	}
	in := input(r, []Job{{ID: "j", Kind: KindAnyDay, Calendar: "XNYS", Datasets: []string{"obs.a"}}}, testForm)
	in.Gaps = gapviewstore.Reader{Contracts: []completeness.Contract{ct}, Store: st}
	d := build(t, in)
	got := map[string]bool{}
	var row Dataset
	for _, ds := range d.Datasets {
		if ds.DatasetID == "obs.a" {
			row = ds
		}
	}
	for _, c := range row.Cells {
		if c.State == "missing" {
			got[string(c.Day)] = true
		}
	}
	inWindow := 0
	for _, c := range row.Cells {
		if want[string(c.Day)] {
			inWindow++
			if !got[string(c.Day)] {
				t.Fatalf("gap %s of the gap function is not on the page", c.Day)
			}
		}
	}
	if inWindow == 0 || len(got) != inWindow {
		t.Fatalf("page gaps %v, gap function %v", got, want)
	}
	if row.GapDays != len(got) {
		t.Fatalf("gap_days %d, want %d", row.GapDays, len(got))
	}
	if len(row.Newest) != 1 || row.Newest[0].Day != "2026-03-10" || row.Newest[0].SeriesID != "obs.a" {
		t.Fatalf("data date row %+v, want the stored newest day 2026-03-10", row.Newest)
	}
}

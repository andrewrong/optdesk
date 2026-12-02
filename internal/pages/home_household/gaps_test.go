package home_household_test

import (
	"context"
	"strings"
	"testing"
	"time"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapviewstore"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

const gapDataset = "account.nav"

func navContract() c.Contract {
	return c.Contract{
		Dataset: gapDataset, Currency: c.USD, Scope: c.ScopeAccount, Zone: c.ZoneStorage, Class: c.ClassFlex,
		Fetch: c.Fetch{Source: "ibkr_flex", Backfillable: true},
		Expected: c.Expected{Calendar: c.WeekdayCalendar{}, Frequency: c.Daily, Start: "2026-11-03",
			Subjects: []c.Subject{{ID: "main", Start: "2026-11-03"}}},
	}
}

func TestPageGapsMatchGapFunc(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fetched := time.Date(2026, 11, 10, 1, 0, 0, 0, time.UTC)
	st := observationmem.NewMemory(nil)
	var rows []c.Stored
	for _, d := range []string{"2026-11-03", "2026-11-09", "2026-11-10"} {
		rows = append(rows, c.Stored{Key: c.Key{Dataset: gapDataset, Subject: "main", Day: c.ObservationDay(d)},
			Source: "ibkr_flex", FetchedAt: fetched, Status: c.StatusOK, Value: "1"})
	}
	if err := st.WriteRaw(ctx, rows); err != nil {
		t.Fatal(err)
	}
	ct := navContract()
	stored, err := st.View(ctx, gapDataset, "", "2026-11-03", "2026-11-10")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, g := range c.Gaps(ct, "2026-11-10", stored) {
		if g.Requestable() {
			want = append(want, string(g.Key.Day))
		}
	}
	if len(want) == 0 {
		t.Fatal("test data has no gap")
	}
	cfg := config(full())
	cfg.Gaps = gapviewstore.Reader{Contracts: []c.Contract{ct}, Store: st}
	cfg.GapDataset = gapDataset
	m, _ := build(t, cfg)
	gaps := m["card"].(map[string]any)["gaps"].([]any)
	if len(gaps) != len(want) {
		t.Fatalf("page shows %d gaps, gap function %d (%v)", len(gaps), len(want), want)
	}
	for i, g := range gaps {
		text := g.(map[string]any)["text"].(string)
		if !strings.Contains(text, want[i]) {
			t.Fatalf("gap %d is %q, want day %s", i, text, want[i])
		}
	}
	if txt := m["card"].(map[string]any)["data_times_text"].(string); !strings.HasSuffix(txt, "2026-11-10") {
		t.Fatalf("data_times_text %q, want the stored data date 2026-11-10", txt)
	}
	if m["run_status"] != "partial" {
		t.Fatalf("run_status = %v", m["run_status"])
	}
}

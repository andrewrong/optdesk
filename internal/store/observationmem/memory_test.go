package observationmem_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

const ds = "account.nav"

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func row(day string, src c.Source, st c.Status, val string, at time.Time) c.Stored {
	s := c.Stored{Key: c.Key{Dataset: ds, Subject: "wife", Day: c.ObservationDay(day)}, Source: src, FetchedAt: at, Status: st, Value: val}
	if st == c.StatusSourceAbsent {
		s.Evidence = &c.Evidence{Source: src, From: "2026-11-01", To: "2026-12-01"}
	}
	return s
}

func contract() c.Contract {
	return c.Contract{
		Dataset: ds, Currency: c.USD, Scope: c.ScopeAccount, Zone: c.ZoneStorage, Class: c.ClassFlex,
		Fetch: c.Fetch{Source: "ibkr_flex", Backfillable: true},
		Expected: c.Expected{
			Calendar: c.WeekdayCalendar{}, Frequency: c.Daily, Start: "2026-11-27",
			Subjects: []c.Subject{{ID: "wife", Start: "2026-11-01"}},
		},
	}
}

func TestRawBySource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := observationmem.NewMemory(nil)
	gw := row("2026-11-27", "ibkr_gateway", c.StatusMissing, "", t0)
	fx := row("2026-11-27", "ibkr_flex", c.StatusOK, "100.5", t0.Add(time.Hour))
	if err := m.WriteRaw(ctx, []c.Stored{gw, fx}); err != nil {
		t.Fatal(err)
	}
	raw, err := m.Raw(ctx, ds, "wife", "2026-11-27", "2026-11-27")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw[0].Source != "ibkr_flex" || raw[1].Source != "ibkr_gateway" {
		t.Fatalf("want one row per source, got %+v", raw)
	}
	if raw[1].Status != c.StatusMissing || raw[0].Value != "100.5" {
		t.Fatalf("a source's row was altered by the other: %+v", raw)
	}
}

func TestMergedViewEitherSource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tests := []struct {
		name string
		rows []c.Stored
		want c.Source
	}{
		{
			"gateway fails, flex has value",
			[]c.Stored{row("2026-11-27", "ibkr_gateway", c.StatusMissing, "", t0), row("2026-11-27", "ibkr_flex", c.StatusOK, "1", t0)},
			"ibkr_flex",
		},
		{
			"flex absent, gateway has value",
			[]c.Stored{
				row("2026-11-27", "ibkr_gateway", c.StatusOK, "2", t0),
				row("2026-11-27", "ibkr_flex", c.StatusSourceAbsent, "", t0.Add(time.Hour)),
			},
			"ibkr_gateway",
		},
		{
			"both valid, newest fetch wins",
			[]c.Stored{
				row("2026-11-27", "ibkr_gateway", c.StatusOK, "2", t0),
				row("2026-11-27", "ibkr_flex", c.StatusOK, "3", t0.Add(time.Hour)),
			},
			"ibkr_flex",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := observationmem.NewMemory(nil)
			if err := m.WriteRaw(ctx, tt.rows); err != nil {
				t.Fatal(err)
			}
			view, err := m.View(ctx, ds, "wife", "2026-11-01", "2026-12-01")
			if err != nil {
				t.Fatal(err)
			}
			if len(view) != 1 || view[0].Source != tt.want {
				t.Fatalf("want one row from %s, got %+v", tt.want, view)
			}
			gaps := c.Gaps(contract(), "2026-11-28", view)
			if len(gaps) != 0 {
				t.Fatalf("a day with a value of either source is no gap, got %+v", gaps)
			}
		})
	}
}

func TestMergedViewGapWhenNoSourceHasValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := observationmem.NewMemory(nil)
	_ = m.WriteRaw(ctx, []c.Stored{row("2026-11-27", "ibkr_gateway", c.StatusMissing, "", t0)})
	view, _ := m.View(ctx, ds, "wife", "2026-11-01", "2026-12-01")
	got := c.Gaps(contract(), "2026-11-27", view)
	if len(got) != 1 || got[0].Key.Day != "2026-11-27" {
		t.Fatalf("want the one gap of 11-27, got %+v", got)
	}
}

func TestBackfillIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := observationmem.NewMemory(nil)
	rows := []c.Stored{row("2026-11-27", "ibkr_flex", c.StatusOK, "1", t0), row("2026-11-30", "ibkr_flex", c.StatusOK, "2", t0)}
	for range 3 {
		if err := m.WriteRaw(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := m.Raw(ctx, ds, "", "2026-11-01", "2026-12-01")
	if len(raw) != 2 {
		t.Fatalf("repeated backfill made duplicates: %d rows", len(raw))
	}
	// A late, older fetch does not replace the newer row.
	old := row("2026-11-27", "ibkr_flex", c.StatusOK, "OLD", t0.Add(-time.Hour))
	_ = m.WriteRaw(ctx, []c.Stored{old})
	raw, _ = m.Raw(ctx, ds, "", "2026-11-27", "2026-11-27")
	if raw[0].Value != "1" {
		t.Fatalf("older fetch replaced newer: %+v", raw[0])
	}
}

func TestWriteRawRejectsSourceAbsentWithoutEvidence(t *testing.T) {
	t.Parallel()
	bad := row("2026-11-27", "fred", c.StatusSourceAbsent, "", t0)
	bad.Evidence = nil
	if err := observationmem.NewMemory(nil).WriteRaw(context.Background(), []c.Stored{bad}); err == nil {
		t.Fatal("source_absent without evidence must be refused")
	}
}

func TestLedgerNoCompletion(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[observation.Attempt]()
	for f := range typ.Fields() {
		n := strings.ToLower(f.Name)
		for _, bad := range []string{"present", "ok", "done", "complete", "status", "finished"} {
			if n == bad {
				t.Errorf("Attempt has completion field %s", f.Name)
			}
		}
	}
	ctx := context.Background()
	m := observationmem.NewMemory(nil)
	key := c.Key{Dataset: ds, Subject: "wife", Day: "2026-11-27"}
	ev := &c.Evidence{Source: "ibkr_flex", From: "2026-11-01", To: "2026-12-01"}
	_ = m.RecordAttempt(ctx, key, t0, t0.Add(time.Hour), "timeout", nil)
	_ = m.RecordAttempt(ctx, key, t0.Add(2*time.Hour), t0.Add(4*time.Hour), "", ev)
	got, _ := m.Attempts(ctx, ds)
	if len(got) != 1 || got[0].Attempts != 2 || got[0].Evidence == nil || got[0].LastError != "" {
		t.Fatalf("ledger row: %+v", got)
	}
	// Attempts never change the gap: the store alone decides.
	if g := c.Gaps(contract(), "2026-11-28", nil); len(g) == 0 {
		t.Fatal("a recorded attempt must not close a gap")
	}
}

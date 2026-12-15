package observationpg

import (
	"context"
	"strings"
	"testing"
	"time"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

type fakeDB struct {
	execs []string
	inTx  int
}

func (f *fakeDB) InTx(_ context.Context, fn func(execer) error) error { f.inTx++; return fn(f) }
func (f *fakeDB) Exec(_ context.Context, sql string, _ ...any) (int64, error) {
	f.execs = append(f.execs, sql)
	return 1, nil
}
func (f *fakeDB) Select(context.Context, string, []any, func(scanner) error) error { return nil }
func (f *fakeDB) Close() error                                                     { return nil }

func TestBackfillIdempotentSQL(t *testing.T) {
	t.Parallel()
	db := &fakeDB{}
	s := &Store{db: db}
	fetched := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	row := c.Stored{Key: c.Key{Dataset: "d", Subject: "s", Day: "2026-11-27"}, Source: "fred", FetchedAt: fetched, Status: c.StatusOK, Value: "1"}
	if err := s.WriteRaw(context.Background(), []c.Stored{row, row}); err != nil {
		t.Fatal(err)
	}
	if db.inTx != 1 || len(db.execs) != 2 {
		t.Fatalf("one transaction, one upsert per row: %d tx, %d execs", db.inTx, len(db.execs))
	}
	if !strings.Contains(db.execs[0], "ON CONFLICT (dataset, subject, obs_day, source) DO UPDATE") {
		t.Fatal("write must be an upsert by (key, source)")
	}
}

func TestWriteRawRefusesBadRow(t *testing.T) {
	t.Parallel()
	db := &fakeDB{}
	fetched := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	bad := c.Stored{Key: c.Key{Dataset: "d", Day: "2026-11-27"}, Source: "fred", FetchedAt: fetched, Status: c.StatusSourceAbsent}
	if err := (&Store{db: db}).WriteRaw(context.Background(), []c.Stored{bad}); err == nil || len(db.execs) != 0 {
		t.Fatalf("source_absent without evidence must be refused before any write: %v", err)
	}
}

func TestLedgerNoCompletionColumns(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"present", "done", "complete", " ok "} {
		if strings.Contains(attemptSQL, bad) || strings.Contains(attemptsSQL, bad) {
			t.Errorf("ledger SQL mentions %q", bad)
		}
	}
}

// tableDB answers each SELECT by the table its SQL names: rows are (subject, day) pairs. Anything else, the view
// rd.observation_view_r1 among it, is empty, as it is for jobs that never write ops.observation_raw.
type tableDB struct {
	fakeDB
	tables map[string][][2]string
	asked  []string
}

type pairScanner [2]string

func (p pairScanner) Scan(dest ...any) error {
	vals := []string{p[0], p[1], "test", "present"}
	for i, d := range dest {
		if s, ok := d.(*string); ok && i < len(vals) {
			*s = vals[i]
		}
	}
	return nil
}

func (f *tableDB) Select(_ context.Context, sql string, _ []any, scan func(scanner) error) error {
	f.asked = append(f.asked, sql)
	for table, rows := range f.tables {
		if !strings.Contains(sql, table) {
			continue
		}
		for _, r := range rows {
			if err := scan(pairScanner(r)); err != nil {
				return err
			}
		}
	}
	return nil
}

func barsContract(subjects ...string) c.Contract {
	var ss []c.Subject
	for _, s := range subjects {
		ss = append(ss, c.Subject{ID: s})
	}
	return c.Contract{
		Dataset: "obs.price_bar", Currency: c.USD, Scope: c.ScopeMarket, Zone: c.ZoneDisplay,
		Expected: c.Expected{Calendar: c.WeekdayCalendar{}, Frequency: c.Daily, Start: "2026-12-02", Subjects: ss},
		Fetch:    c.Fetch{Source: "ibkr", Backfillable: true}, Class: c.ClassBars,
	}
}

// covers: A1
func TestCatchupPresenceFromPriceBarTable(t *testing.T) {
	t.Parallel()
	db := &tableDB{tables: map[string][][2]string{
		"rd.price_bar_r1": {{"INTU", "2026-12-02"}, {"stock:INTU", "2026-12-02"}, {"sym:INTU", "2026-12-02"}},
	}}
	s := (&Store{db: db}).WithPresence(fakePresence{db})
	stored, err := s.View(context.Background(), "obs.price_bar", "", "2026-12-02", "2026-12-03")
	if err != nil {
		t.Fatal(err)
	}
	gaps := c.Gaps(barsContract("INTU"), "2026-12-03", stored)
	if len(gaps) != 1 || gaps[0].Key.Subject != "INTU" || gaps[0].Key.Day != "2026-12-03" {
		t.Fatalf("gaps %+v, want only INTU on 2026-12-03 (12-02 has a row in the table)", gaps)
	}
	if got := c.Gaps(barsContract("TSLA"), "2026-12-03", stored); len(got) != 2 {
		t.Fatalf("gaps %+v, want both days of TSLA, which has no row", got)
	}
}

// fakePresence answers View from the rows of tableDB, as package presence does from the real tables.
type fakePresence struct{ db *tableDB }

func (fakePresence) Registered(string) bool { return true }

func (f fakePresence) View(ctx context.Context, dataset, subject string, from, to c.ObservationDay) ([]c.Stored, error) {
	return presence.New(func(ctx context.Context, sql, _, _ string) ([]presence.Row, error) {
		var out []presence.Row
		err := f.db.Select(ctx, sql, nil, func(sc scanner) error {
			var r presence.Row
			var day string
			if err := sc.Scan(&r.Subject, &day, &r.Source, &r.Value); err != nil {
				return err
			}
			r.Day = c.ObservationDay(day)
			out = append(out, r)
			return nil
		})
		return out, err
	}).View(ctx, dataset, subject, from, to)
}

// covers: A1
func TestViewReadsNothingFromOpsSchema(t *testing.T) {
	t.Parallel()
	db := &tableDB{tables: map[string][][2]string{"rd.series_point_r1": {{"DGS10", "2026-12-02"}}}}
	s := (&Store{db: db}).WithPresence(fakePresence{db})
	if _, err := s.View(context.Background(), "obs.series_point", "", "2026-12-01", "2026-12-03"); err != nil {
		t.Fatal(err)
	}
	if len(db.asked) == 0 {
		t.Fatal("no statement ran")
	}
	for _, q := range db.asked {
		if strings.Contains(q, "ops.") {
			t.Fatalf("View reads the ops schema, which the pages role cannot: %s", q)
		}
	}
}

//go:build pg

package workitempg

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

var at = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func newDatabase(t *testing.T) string {
	t.Helper()
	return pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner", "ot_w_fundamental"},
		"0118_work_item.sql", "0122_work_item_input.sql")
}

func open(t *testing.T, name string) workitemapi.Store {
	t.Helper()
	s, err := Open(context.Background(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// sampleItems gives the items of the captured progress rows: the last finished day is done, the first day of a gap is
// pending and every skipped day is confirmed_none. A day of a monthly series is the first day of its month.
func sampleItems(t *testing.T) []workitemapi.Item {
	t.Helper()
	raw, err := os.ReadFile("testdata/fill_progress.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	column := map[string]int{}
	for i, name := range strings.Split(lines[0], "\t") {
		column[name] = i
	}
	var out []workitemapi.Item
	for _, line := range lines[1:] {
		f := strings.Split(line, "\t")
		add := func(day string, state workitemapi.State, next time.Time) {
			out = append(out, workitemapi.Item{
				Key: workitemapi.Key{DatasetID: f[column["dataset_id"]], SubjectKey: f[column["subject_key"]],
					Day: contracts.Day(day)},
				State: state, NextTryAt: next,
			})
		}
		add(f[column["done_through"]], workitemapi.StateDone, time.Time{})
		if gap := f[column["gap_from"]]; gap != "NULL" {
			add(gap, workitemapi.StatePending, at)
		}
		if skipped := strings.Trim(f[column["skipped"]], "{}"); skipped != "" {
			for day := range strings.SplitSeq(skipped, ",") {
				add(day, workitemapi.StateConfirmedNone, time.Time{})
			}
		}
	}
	return out
}

func get(t *testing.T, s workitemapi.Store, key workitemapi.Key) workitemapi.Item {
	t.Helper()
	it, ok, err := s.Get(context.Background(), key)
	if err != nil || !ok {
		t.Fatalf("get %v: found %v, %v", key, ok, err)
	}
	return it
}

// covers: A7
func TestWorkItemOneRowPerItemPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, newDatabase(t))
	items := sampleItems(t)
	if n, err := s.Insert(ctx, items); err != nil || n != len(items) {
		t.Fatalf("insert: added %d of %d, %v", n, len(items), err)
	}
	for _, want := range items {
		if got := get(t, s, want.Key); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}

	open := slices.IndexFunc(items, func(it workitemapi.Item) bool { return it.State == workitemapi.StatePending })
	if open < 0 {
		t.Fatal("no gap in the sample")
	}
	full := items[open]
	full.State, full.Attempts, full.Deadline = workitemapi.StateRunning, 2, at.Add(time.Hour)
	full.LastTryAt, full.FirstNoneAt = at.Add(-time.Hour), at.Add(-48*time.Hour)
	full.LastNoneAt = at.Add(-24 * time.Hour)
	full.SourceReply = "162 Historical Market Data Service error message:HMDS query returned no data"
	if err := s.Update(ctx, []workitemapi.Item{full}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, full.Key); !reflect.DeepEqual(got, full) {
		t.Fatalf("after update: got %+v, want %+v", got, full)
	}

	if n, err := s.Insert(ctx, items); err != nil || n != 0 {
		t.Fatalf("second insert: added %d, %v", n, err)
	}
	if got := get(t, s, full.Key); !reflect.DeepEqual(got, full) {
		t.Fatalf("after second insert: got %+v, want %+v", got, full)
	}

	// All or nothing: a key that is not stored keeps the other update out.
	missing := workitemapi.Item{Key: workitemapi.Key{DatasetID: "d", SubjectKey: "s", Day: "2026-12-01"},
		State: workitemapi.StateDone}
	changed := full
	changed.Attempts = 3
	if err := s.Update(ctx, []workitemapi.Item{changed, missing}); err == nil {
		t.Fatal("update of a missing item succeeded")
	}
	if got := get(t, s, full.Key); got.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", got.Attempts)
	}
	if _, ok, err := s.Get(ctx, missing.Key); ok || err != nil {
		t.Fatalf("get of a missing item: found %v, %v", ok, err)
	}

	// A finished item has no next time.
	finished := full
	finished.State, finished.NextTryAt, finished.Deadline = workitemapi.StateConfirmedNone, time.Time{}, time.Time{}
	if err := s.Update(ctx, []workitemapi.Item{finished}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, s, full.Key); !reflect.DeepEqual(got, finished) {
		t.Fatalf("finished: got %+v, want %+v", got, finished)
	}
}

func TestWorkItemDuePG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, newDatabase(t))
	item := func(name string, state workitemapi.State, next, deadline time.Time) workitemapi.Item {
		return workitemapi.Item{Key: workitemapi.Key{DatasetID: "d", SubjectKey: name, Day: "2026-12-01"},
			State: state, NextTryAt: next, Deadline: deadline}
	}
	past := at.Add(-time.Hour)
	items := []workitemapi.Item{
		item("pending", workitemapi.StatePending, at, time.Time{}),
		item("retry", workitemapi.StateRetry, past, time.Time{}),
		item("later", workitemapi.StateRetry, at.Add(time.Second), time.Time{}),
		item("running", workitemapi.StateRunning, past, at),
		item("stale", workitemapi.StateRunning, at.Add(-2*time.Hour), past),
		item("done", workitemapi.StateDone, time.Time{}, time.Time{}),
		item("none", workitemapi.StateConfirmedNone, time.Time{}, time.Time{}),
		item("given up", workitemapi.StateGivenUp, time.Time{}, time.Time{}),
	}
	if _, err := s.Insert(ctx, items); err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[int][]string{10: {"stale", "retry", "pending"}, 1: {"stale"}} {
		due, err := s.Due(ctx, at, limit)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range due {
			got = append(got, it.SubjectKey)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("due, limit %d = %v, want %v", limit, got, want)
		}
	}
}

// covers: A8
func TestWorkItemDueUsesPartialIndexPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	admin := pgtest.ConnAs(t, newDatabase(t))
	// A million rows: most finished, many open but not yet due, and a few due.
	for _, q := range []string{
		`INSERT INTO ops.work_item (dataset_id, subject_key, day, state)
SELECT 'd', 's' || (n % 100), date '2000-01-01' + n / 100, 'done' FROM generate_series(1, 949995) n`,
		`INSERT INTO ops.work_item (dataset_id, subject_key, day, state, next_try_at)
SELECT 'later', 's' || (n % 100), date '2000-01-01' + n / 100, 'retry', timestamptz '2026-12-25T11:00:00Z' + n * interval '1 second'
FROM generate_series(1, 50000) n`,
		`INSERT INTO ops.work_item (dataset_id, subject_key, day, state, next_try_at)
SELECT 'due', 's', date '2000-01-01' + n, 'retry', '2026-12-25T09:00:00Z' FROM generate_series(1, 5) n`,
		`ANALYZE ops.work_item`,
	} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := admin.Query(ctx, "EXPLAIN "+dueSQL, at, 100)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	// The condition on next_try_at must bound the index scan, not filter the open rows after it.
	if !strings.Contains(plan, "work_item_open_idx") || !strings.Contains(plan, "Index Cond: (next_try_at <=") ||
		strings.Contains(plan, "Seq Scan") {
		t.Fatalf("plan:\n%s", plan)
	}
}

// covers: A7
func TestWorkItemGrantsPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	const insert = `INSERT INTO ops.work_item (dataset_id, subject_key, day, state) VALUES ($1, 's', '2026-12-01', 'done')`
	cases := []struct {
		role, query string
		args        []any
		allowed     bool
	}{
		{"ot_runner", insert, []any{"runner"}, true},
		{"ot_runner", `UPDATE ops.work_item SET attempts = 1`, nil, true},
		{"ot_runner", `SELECT * FROM rd.work_item_r1`, nil, true},
		{"ot_runner", `DELETE FROM ops.work_item`, nil, false},
		{"ot_runner", `TRUNCATE ops.work_item`, nil, false},
		{"ot_ro_pages", `SELECT * FROM rd.work_item_r1`, nil, true},
		{"ot_ro_pages", `SELECT * FROM ops.work_item`, nil, false},
		{"ot_ro_pages", `UPDATE rd.work_item_r1 SET attempts = 1`, nil, false},
		{"ot_w_fundamental", insert, []any{"other"}, false},
		{"ot_w_fundamental", `SELECT * FROM rd.work_item_r1`, nil, false},
	}
	for _, c := range cases {
		conn, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, c.role))
		if err != nil {
			t.Fatal(err)
		}
		_, err = conn.Exec(ctx, c.query, c.args...)
		_ = conn.Close(ctx)
		var pe *pgconn.PgError
		denied := errors.As(err, &pe) && pe.Code == "42501"
		if c.allowed && err != nil || !c.allowed && !denied {
			t.Errorf("%s: %s: err = %v, allowed = %v", c.role, c.query, err, c.allowed)
		}
	}
}

func TestGivenUpReadsOnlyTheItemsGivenUp(t *testing.T) {
	t.Parallel()
	name := newDatabase(t)
	s := open(t, name)
	key := func(subject string) workitemapi.Key {
		return workitemapi.Key{DatasetID: "obs.price_bar", SubjectKey: subject, Day: "2026-12-23"}
	}
	items := []workitemapi.Item{
		{Key: key("stock:SPY"), State: workitemapi.StateGivenUp, Attempts: 4, LastTryAt: at, SourceReply: "refused"},
		{Key: key("index:SPX"), State: workitemapi.StateRetry, Attempts: 1, NextTryAt: at},
	}
	if _, err := s.Insert(context.Background(), items); err != nil {
		t.Fatal(err)
	}
	r, err := OpenGivenUp(context.Background(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	got, err := r.GivenUp(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, items[:1]) {
		t.Fatalf("given up %+v, want %+v", got, items[:1])
	}
}

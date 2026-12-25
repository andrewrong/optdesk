//go:build pg

package fillprogresspg

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogressapi"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func newDatabase(t *testing.T) string {
	t.Helper()
	return pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner", "ot_w_fundamental"},
		"0114_fill_progress.sql", "0117_fill_progress_empty_runs.sql")
}

func open(t *testing.T, name, role string) fillprogressapi.Store {
	t.Helper()
	s, err := Open(context.Background(), pgtest.ConnURL(t, name, role))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// covers: A7
func TestFillProgressRoundTripPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t, newDatabase(t), "ot_runner")
	got, err := s.List(ctx, "obs.price_bar")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: %#v, %v", got, err)
	}
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	full := fillprogressapi.Progress{
		DatasetID: "obs.price_bar", SubjectKey: "b", StartDay: "2026-12-01", DoneThrough: "2026-12-03",
		GapFrom: "2026-12-04", EmptyTries: 1, EmptyDay: "2026-12-09", EmptyThrough: "2026-12-07",
		Skipped: []contracts.Day{"2026-12-02"}, TriedThrough: "2026-12-08", LastTryAt: at,
		NextTryAt: at.Add(time.Hour), FailCount: 2, NewTriedThrough: "2026-12-10",
		NewNextTryAt: at.Add(2 * time.Hour), NewFailCount: 1, LastError: "source down", UpdatedAt: at,
		EmptyRuns: []fillprogressapi.EmptyRun{
			{From: "2026-12-04", Through: "2026-12-07", Tries: 1, Day: "2026-12-09", At: at},
			{From: "2026-12-09", Through: "2026-12-09", Tries: 2, Day: "2026-12-10", At: at.Add(time.Minute)},
		},
	}
	bare := fillprogressapi.Progress{DatasetID: "obs.price_bar", SubjectKey: "a", UpdatedAt: at}
	other := fillprogressapi.Progress{DatasetID: "obs.fx_rate", SubjectKey: "a", UpdatedAt: at}
	if err := s.Put(ctx, []fillprogressapi.Progress{full, bare, other}); err != nil {
		t.Fatal(err)
	}
	got, err = s.List(ctx, "obs.price_bar")
	if err != nil || !reflect.DeepEqual(got, []fillprogressapi.Progress{bare, full}) {
		t.Fatalf("list = %+v, %v", got, err)
	}

	// A second Put of the same key replaces every column, back to unset too.
	replaced := fillprogressapi.Progress{DatasetID: "obs.price_bar", SubjectKey: "b", UpdatedAt: at.Add(time.Minute)}
	if err := s.Put(ctx, []fillprogressapi.Progress{replaced}); err != nil {
		t.Fatal(err)
	}
	got, err = s.List(ctx, "obs.price_bar")
	if err != nil || !reflect.DeepEqual(got, []fillprogressapi.Progress{bare, replaced}) {
		t.Fatalf("after replace: %+v, %v", got, err)
	}

	// All or nothing: a bad row keeps the good one out.
	bad := fillprogressapi.Progress{DatasetID: "obs.fx_rate", SubjectKey: "c", StartDay: "not a day", UpdatedAt: at}
	good := fillprogressapi.Progress{DatasetID: "obs.fx_rate", SubjectKey: "d", UpdatedAt: at}
	if err := s.Put(ctx, []fillprogressapi.Progress{good, bad}); err == nil {
		t.Fatal("Put of a bad day succeeded")
	}
	got, err = s.List(ctx, "obs.fx_rate")
	if err != nil || len(got) != 1 {
		t.Fatalf("fx rows = %+v, %v; want only the first Put's", got, err)
	}
}

// covers: A7
func TestFillProgressGrantsPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	const insert = `INSERT INTO ops.fill_progress (dataset_id, subject_key, updated_at) VALUES ('d', $1, now())`
	cases := []struct {
		role, query string
		args        []any
		allowed     bool
	}{
		{"ot_runner", insert, []any{"runner"}, true},
		{"ot_runner", `UPDATE ops.fill_progress SET fail_count = 1`, nil, true},
		{"ot_runner", `SELECT * FROM ops.fill_progress`, nil, true},
		{"ot_runner", `SELECT * FROM rd.fill_progress_r1`, nil, true},
		{"ot_runner", `DELETE FROM ops.fill_progress`, nil, false},
		{"ot_runner", `TRUNCATE ops.fill_progress`, nil, false},
		{"ot_ro_pages", `SELECT * FROM rd.fill_progress_r1`, nil, true},
		{"ot_ro_pages", `SELECT * FROM ops.fill_progress`, nil, false},
		{"ot_ro_pages", `UPDATE rd.fill_progress_r1 SET fail_count = 1`, nil, false},
		{"ot_w_fundamental", insert, []any{"other"}, false},
		{"ot_w_fundamental", `SELECT * FROM rd.fill_progress_r1`, nil, false},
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

// A row written before the column has no records of empty answers and reads with the columns it has.
func TestFillProgressOldRowPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	conn, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	_, err = conn.Exec(ctx, `INSERT INTO ops.fill_progress (dataset_id, subject_key, gap_from, empty_tries, empty_day,
  empty_through, updated_at) VALUES ('d', 's', '2026-12-04', 1, '2026-12-09', '2026-12-07', '2026-12-10T12:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := open(t, name, "ot_runner").List(ctx, "d")
	want := []fillprogressapi.Progress{{DatasetID: "d", SubjectKey: "s", GapFrom: "2026-12-04", EmptyTries: 1,
		EmptyDay: "2026-12-09", EmptyThrough: "2026-12-07", UpdatedAt: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %+v, %v", got, err)
	}
}

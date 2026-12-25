//go:build pg

package strategyresultpg

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidate"
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// rangeDatabase has the old candidate table, the result table and the instrument names: 7 and 9 are both AAPL,
// 8 is MSFT, the options 40 to 49 are USD and 50 is JPY.
func rangeDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_w_candidate", "ot_runner"})
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	exec := func(q string) {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	migration := func(file string) {
		raw, err := os.ReadFile("../../../migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		exec(strings.Replace(up, "-- +goose Up", "", 1))
	}
	exec(`CREATE SCHEMA IF NOT EXISTS rd`)
	for _, f := range []string{"0018_candidates.sql", "0027_candidate_settings_version.sql",
		"0061_candidate_currency.sql", "0108_candidate_run_slot.sql"} {
		migration(f)
	}
	exec(`CREATE SCHEMA IF NOT EXISTS master`)
	exec(`CREATE TABLE master.instrument (instrument_id bigint PRIMARY KEY, instrument_type text, name text, currency text)`)
	exec(`INSERT INTO master.instrument SELECT g, 'option', 'o' || g, 'USD' FROM generate_series(40, 49) g`)
	exec(`INSERT INTO master.instrument VALUES (50, 'option', 'o50', 'JPY'), (7, 'stock', 'AAPL', 'USD'),
		(8, 'stock', 'MSFT', 'USD'), (9, 'index', 'AAPL', 'USD')`)
	exec(`GRANT USAGE ON SCHEMA master TO ot_owner`)
	exec(`GRANT SELECT ON master.instrument TO ot_owner`)
	for _, f := range []string{"0010_instrument_names_view.sql", "0087_candidate_reader_instrument_grant.sql",
		"0042_strategy_result.sql"} {
		migration(f)
	}
	return name
}

func TestCandidateRangeSameAsPerDay(t *testing.T) { // covers: A4
	t.Parallel()
	ctx := context.Background()
	name := rangeDatabase(t)
	open := func(role string) (*candidate.Store, strategyresult.Store) {
		old, err := candidate.Open(ctx, pgtest.ConnURL(t, name, role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = old.Close() })
		res, err := Open(ctx, pgtest.ConnURL(t, name, role))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = res.Close() })
		return old, res
	}
	writeOld, writeRes := open("ot_w_candidate")

	// row is a row of instrument inst over underlying und, written by run at hour of its day.
	row := func(day contracts.Day, kind, run string, hour, inst, und int, alias string, rank int) store.Candidate {
		d, err := time.Parse(time.DateOnly, string(day))
		if err != nil {
			t.Fatal(err)
		}
		c := fullCandidate()
		c.SessionDay, c.Kind, c.RunID, c.InstrumentID, c.UnderlyingID, c.Alias = day, kind, run, inst, und, alias
		c.Rank, c.ComputedAt = &rank, d.Add(time.Duration(hour)*time.Hour)
		return c
	}
	oldRows := []store.Candidate{
		// Two runs of one day: the newer one counts, and a newer run of yen rows only does not.
		row("2026-11-13", "short_put", "a", 14, 40, 7, "", 1),
		row("2026-11-13", "short_put", "b", 15, 41, 9, "", 2),
		row("2026-11-13", "short_put", "b", 15, 42, 7, "", 1),
		row("2026-11-13", "short_put", "b", 15, 43, 8, "", 3),
		row("2026-11-13", "short_put", "j", 16, 50, 7, "", 1),
		// The newer run has no AAPL row, so AAPL has none.
		row("2026-11-13", "covered_call", "a", 14, 40, 7, "main", 1),
		row("2026-11-13", "covered_call", "b", 15, 41, 8, "main", 1),
		row("2026-11-13", "held_call_guard", "a", 15, 40, 7, "main", 1),
		row("2026-11-13", "held_call_guard", "a", 15, 40, 7, "other", 2),
		// Old rows of days that also have result runs, and of a day that has none.
		row("2026-11-12", "short_put", "a", 14, 40, 7, "", 1),
		row("2026-11-12", "covered_call", "a", 14, 40, 7, "main", 1),
		row("2026-11-11", "short_put", "a", 14, 40, 7, "", 1),
		row("2026-11-10", "short_put", "a", 14, 40, 9, "", 1),
		row("2026-11-05", "short_put", "a", 14, 40, 7, "", 1),
	}
	if _, err := writeOld.InsertCandidates(ctx, oldRows); err != nil {
		t.Fatal(err)
	}
	var results []strategyresult.Row
	for _, c := range []store.Candidate{
		row("2026-11-12", "short_put", "ra", 14, 44, 7, "", 1),
		row("2026-11-12", "short_put", "rb", 15, 45, 7, "", 2),
		row("2026-11-12", "short_put", "rb", 15, 46, 9, "", 1),
		row("2026-11-12", "short_put", "rb", 15, 47, 8, "", 3),
		row("2026-11-11", "short_put", "ra", 14, 44, 7, "", 1),
		row("2026-11-11", "short_put", "rb", 15, 45, 8, "", 1),
	} {
		results = append(results, pack(c))
	}
	if _, err := writeRes.InsertResults(ctx, results); err != nil {
		t.Fatal(err)
	}

	old, res := open("ot_ro_pages")
	perDay := NewCandidateReader(res, old)
	ranged := NewRangeReader(res.(candidaterange.ResultReader), old)

	named, err := ranged.UnderlyingIDs(ctx, []string{"AAPL"})
	if err != nil || len(named) != 2 || named[0].InstrumentID != 7 || named[1].InstrumentID != 9 || named[1].Name != "AAPL" {
		t.Fatalf("underlying ids = %+v, %v", named, err)
	}
	kinds := []string{"short_put", "covered_call", "held_call_guard"}
	ids := []int{7, 9}
	var want []store.Candidate
	for _, day := range []contracts.Day{"2026-11-13", "2026-11-12", "2026-11-11", "2026-11-10", "2026-11-09",
		"2026-11-08", "2026-11-07", "2026-11-06"} {
		for _, kind := range kinds {
			rows, err := perDay.Candidates(ctx, day, kind)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range rows {
				if slices.Contains(ids, c.UnderlyingID) {
					want = append(want, c)
				}
			}
		}
	}
	got, err := ranged.CandidatesRange(ctx, "2026-11-06", "2026-11-13", kinds, ids)
	if err != nil {
		t.Fatal(err)
	}
	// 11-13: two short puts and two guards; 11-12: two results and one covered call; 11-11: none; 11-10: one.
	if len(want) != 8 || !reflect.DeepEqual(got, want) {
		t.Fatalf("range (%d rows):\n%+v\nper day (%d rows):\n%+v", len(got), got, len(want), want)
	}
}

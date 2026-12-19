//go:build pg

package candidate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

var nonIdent = regexp.MustCompile(`[^a-z0-9]+`)

// newDatabase makes a throwaway database with the roles and migration 0018, dropped in t.Cleanup.
func newDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, os.Getenv("PGDATABASE"), ""))
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	if _, err := admin.Exec(ctx, `SELECT pg_advisory_lock(54)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"ot_owner", "ot_w_candidate", "ot_ro_pages"} {
		var have bool
		if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, r).Scan(&have); err != nil {
			t.Fatal(err)
		}
		if !have {
			if _, err := admin.Exec(ctx, "CREATE ROLE "+r+" LOGIN PASSWORD '"+pgtest.RolePassword+"'"); err != nil {
				t.Fatalf("create role %s: %v", r, err)
			}
		}
	}
	_, _ = admin.Exec(ctx, `SELECT pg_advisory_unlock(54)`)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := nonIdent.ReplaceAllString(strings.ToLower(t.Name()), "_")
	if len(name) > 40 {
		name = name[:40]
	}
	name += "_" + hex.EncodeToString(suffix)
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		defer func() { _ = admin.Close(ctx) }()
		if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	for _, file := range []string{"0018_candidates.sql", "0027_candidate_settings_version.sql", "0061_candidate_currency.sql", "0108_candidate_run_slot.sql"} {
		raw, err := os.ReadFile("../../../migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
			t.Fatalf("apply %s: %v", file, err)
		}
	}
	// master.instrument as the read-time currency derivation sees it, with the page view of 0010 over it; the
	// instruments 40 to 49 are USD so the rows of the older tests keep their currency.
	raw, err := os.ReadFile("../../../migrations/0010_instrument_names_view.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	for _, q := range []string{
		`CREATE SCHEMA IF NOT EXISTS master`,
		`CREATE TABLE master.instrument (instrument_id bigint PRIMARY KEY, instrument_type text, name text, currency text)`,
		`INSERT INTO master.instrument SELECT g, 'option', 'o' || g, 'USD' FROM generate_series(40, 49) g`,
		`GRANT USAGE ON SCHEMA master TO ot_owner`,
		`GRANT SELECT ON master.instrument TO ot_owner`, // the view runs with the rights of its owner
		strings.Replace(up, "-- +goose Up", "", 1),
		grantUp(t),
	} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("instrument fixture: %v", err)
		}
	}
	if _, err := admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO ot_w_candidate`); err != nil {
		t.Fatal(err)
	}
	return name
}

func pgSample(runID string, at time.Time, instrument int, rank *int) store.Candidate {
	return store.Candidate{
		SessionDay: "2026-11-06", RunID: runID, Kind: "short_put", InstrumentID: instrument, Alias: "",
		RuleVersion: "v1", Issuer: "AAPL", UnderlyingID: 7, Expiry: "2026-12-18", DTE: 42, Right: "put",
		Strike: "180", Multiplier: 100, BidEod: "2.15", Ask: ptr("2.2"), BreakEven: "177.85", Status: "ok",
		Gates: `[]`, Marks: `[]`, Fits: `{"A":"fit"}`, EarningsState: "listed", Rank: rank, ComputedAt: at,
	}
}

func TestCandidateRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	in := pgSample("r1", time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC), 42, ptr(1))
	in.NextEarnings = ptr(contracts.Day("2027-01-28"))
	if n, err := st.InsertCandidates(ctx, []store.Candidate{in}); err != nil || n != 1 {
		t.Fatalf("insert = %d, %v", n, err)
	}
	got, err := st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(got) != 1 {
		t.Fatalf("read = %v, %v", got, err)
	}
	if !got[0].ComputedAt.Equal(in.ComputedAt) {
		t.Errorf("computed_at = %v, want %v", got[0].ComputedAt, in.ComputedAt)
	}
	got[0].ComputedAt = in.ComputedAt
	if !reflect.DeepEqual(got[0], in) {
		t.Errorf("row = %+v\nwant  %+v", got[0], in)
	}
	empty, err := st.Candidates(ctx, "2026-11-05", "short_put")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("empty day = %#v, %v", empty, err)
	}
}

func TestCandidateNewestRunWins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	rows := []store.Candidate{
		pgSample("old", t0, 42, ptr(1)),
		pgSample("new", t0.Add(time.Hour), 43, nil),
		pgSample("new", t0.Add(time.Hour), 42, ptr(1)),
	}
	if n, err := st.InsertCandidates(ctx, rows); err != nil || n != 3 {
		t.Fatalf("insert = %d, %v", n, err)
	}
	got, err := st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(got) != 2 {
		t.Fatalf("read = %d rows, %v", len(got), err)
	}
	if got[0].RunID != "new" || got[1].RunID != "new" || got[0].Rank == nil || got[1].Rank != nil {
		t.Errorf("rows = %+v", got)
	}
}

func TestSettingsVersionRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	old := pgSample("old", t0, 42, ptr(1))
	cur := pgSample("new", t0.Add(time.Hour), 42, ptr(1))
	cur.SettingsVersion = ptr(int64(57))
	if _, err := st.InsertCandidates(ctx, []store.Candidate{old}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(got) != 1 || got[0].SettingsVersion != nil {
		t.Fatalf("old run = %+v, %v; want a nil settings version", got, err)
	}
	if _, err := st.InsertCandidates(ctx, []store.Candidate{cur}); err != nil {
		t.Fatal(err)
	}
	got, err = st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(got) != 1 || got[0].SettingsVersion == nil || *got[0].SettingsVersion != 57 {
		t.Fatalf("new run = %+v, %v; want settings version 57", got, err)
	}
}

func TestSettingsVersionMigrationDown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	raw, err := os.ReadFile("../../../migrations/0027_candidate_settings_version.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, down, _ := strings.Cut(string(raw), "-- +goose Down")
	if _, err := c.Exec(ctx, down); err != nil {
		t.Fatalf("down of 0027: %v", err)
	}
	var have bool
	err = c.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = 'candidates' AND table_name = 'option_candidate' AND column_name = 'settings_version')`).Scan(&have)
	if err != nil || have {
		t.Errorf("settings_version still there after down: %v, %v", have, err)
	}
}

func TestCandidateSecondInsertStoresNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	rows := []store.Candidate{pgSample("r1", t0, 42, ptr(1)), pgSample("r1", t0, 43, ptr(2))}
	n1, err1 := st.InsertCandidates(ctx, rows)
	n2, err2 := st.InsertCandidates(ctx, rows)
	if err1 != nil || err2 != nil || n1 != 2 || n2 != 0 {
		t.Fatalf("counts = (%d, %v), (%d, %v); want (2, nil), (0, nil)", n1, err1, n2, err2)
	}
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	var count int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM candidates.option_candidate`).Scan(&count); err != nil || count != 2 {
		t.Errorf("rows = %d, %v; want 2", count, err)
	}
	more := append([]store.Candidate{}, rows...)
	more = append(more, pgSample("r1", t0, 44, ptr(3)))
	if n, err := st.InsertCandidates(ctx, more); err != nil || n != 1 {
		t.Errorf("mixed call = (%d, %v); want (1, nil)", n, err)
	}
}

func TestCandidatesInPerCurrencyRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	if _, err := st.InsertCandidates(ctx, []store.Candidate{pgSample("us", t0, 42, ptr(1))}); err != nil {
		t.Fatal(err)
	}
	jp := candidatecur.Row{Candidate: pgSample("jp", t0.Add(11*time.Hour), 50, ptr(1)), Currency: "JPY"}
	if n, err := st.InsertCandidatesIn(ctx, []candidatecur.Row{jp}); err != nil || n != 1 {
		t.Fatalf("insert = %d, %v", n, err)
	}
	us, err := st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(us) != 1 || us[0].RunID != "us" {
		t.Fatalf("Candidates = %+v, %v; want the null currency US run", us, err)
	}
	got, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "JPY")
	if err != nil || len(got) != 1 || got[0].RunID != "jp" || got[0].Currency != "JPY" {
		t.Fatalf("CandidatesIn JPY = %+v, %v", got, err)
	}
	usIn, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "USD")
	if err != nil || len(usIn) != 1 || usIn[0].RunID != "us" {
		t.Fatalf("CandidatesIn USD = %+v, %v", usIn, err)
	}
}

// seedInstrument adds an option instrument to master.instrument of the test database; a nil currency is null.
func seedInstrument(t *testing.T, name string, id int, currency *string) {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, `INSERT INTO master.instrument VALUES ($1, 'option', 'o', $2)`, id, currency); err != nil {
		t.Fatal(err)
	}
}

type pgLogBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *pgLogBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *pgLogBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func openWriter(t *testing.T, name string) *Store {
	t.Helper()
	st, err := Open(context.Background(), pgtest.ConnURL(t, name, "ot_w_candidate"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// covers: A1
func TestNullCurrencyDerivedFromInstrument(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	seedInstrument(t, name, 60, ptr("EUR"))
	st := openWriter(t, name)
	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	if _, err := st.InsertCandidates(ctx, []store.Candidate{pgSample("r1", t0, 60, ptr(1))}); err != nil {
		t.Fatal(err)
	}
	got, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "EUR")
	if err != nil || len(got) != 1 || got[0].Currency != "EUR" {
		t.Fatalf("CandidatesIn EUR = %+v, %v; want the row in EUR", got, err)
	}
	if usd, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "USD"); err != nil || len(usd) != 0 {
		t.Errorf("CandidatesIn USD = %+v, %v; want none", usd, err)
	}
}

// covers: A2
func TestNullCurrencyJpyInstrumentNotReadAsUsd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	seedInstrument(t, name, 61, ptr("JPY"))
	st := openWriter(t, name)
	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	if _, err := st.InsertCandidates(ctx, []store.Candidate{pgSample("r1", t0, 61, ptr(1))}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Candidates(ctx, "2026-11-06", "short_put"); err != nil || len(got) != 0 {
		t.Errorf("Candidates = %+v, %v; want none", got, err)
	}
	if got, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "USD"); err != nil || len(got) != 0 {
		t.Errorf("CandidatesIn USD = %+v, %v; want none", got, err)
	}
	got, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "JPY")
	if err != nil || len(got) != 1 {
		t.Fatalf("CandidatesIn JPY = %+v, %v; want the row", got, err)
	}
}

// covers: A3
func TestUndeterminableCurrencyExcludedAndLogged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	seedInstrument(t, name, 62, nil)
	buf := &pgLogBuf{}
	st := openWriter(t, name)
	st.log = slog.New(slog.NewTextHandler(buf, nil))
	t0 := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	rows := []store.Candidate{pgSample("r1", t0, 62, ptr(1)), pgSample("r1", t0, 63, ptr(2)), pgSample("r1", t0, 42, ptr(3))}
	if _, err := st.InsertCandidates(ctx, rows); err != nil {
		t.Fatal(err)
	}
	got, err := st.Candidates(ctx, "2026-11-06", "short_put")
	if err != nil || len(got) != 1 || got[0].InstrumentID != 42 {
		t.Fatalf("Candidates = %+v, %v; want only instrument 42", got, err)
	}
	if log := buf.String(); !strings.Contains(log, "level=WARN") || !strings.Contains(log, "excluded=2") {
		t.Errorf("log = %q; want a WARN with excluded=2", log)
	}
}

// covers: A5
func TestExplicitCurrencyKeptAndNewestRunPicked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	seedInstrument(t, name, 64, ptr("USD")) // master says USD, the row says JPY: the row wins
	st := openWriter(t, name)
	t0 := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	old := candidatecur.Row{Candidate: pgSample("old", t0, 64, ptr(1)), Currency: "JPY"}
	cur := candidatecur.Row{Candidate: pgSample("new", t0.Add(time.Hour), 64, ptr(2)), Currency: "JPY"}
	other := candidatecur.Row{Candidate: pgSample("new", t0.Add(time.Hour), 65, ptr(1)), Currency: "JPY"}
	seedInstrument(t, name, 65, nil)
	if _, err := st.InsertCandidatesIn(ctx, []candidatecur.Row{old, cur, other}); err != nil {
		t.Fatal(err)
	}
	got, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "JPY")
	if err != nil || len(got) != 2 || got[0].InstrumentID != 65 || got[1].InstrumentID != 64 || got[0].RunID != "new" {
		t.Fatalf("CandidatesIn JPY = %+v, %v; want the new run, rank order 65 then 64", got, err)
	}
	if usd, err := st.CandidatesIn(ctx, "2026-11-06", "short_put", "USD"); err != nil || len(usd) != 0 {
		t.Errorf("CandidatesIn USD = %+v, %v; want none", usd, err)
	}
}

// grantUp is the Up part of migration 0087, the read right of the candidate role on rd.instrument_r1.
func grantUp(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../migrations/0087_candidate_reader_instrument_grant.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	return strings.Replace(up, "-- +goose Up", "", 1)
}

// covers: A2
func TestOneRunPerSlotInDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	// two independent stores: the old and the new scheduler process of a deploy
	a, b := openWriter(t, name), openWriter(t, name)
	t0 := time.Date(2026, 12, 18, 15, 10, 46, 0, time.UTC)
	row := func(run string, at time.Time) []candidatecur.Row {
		c := pgSample(run, at, 42, ptr(1))
		c.SessionDay = "2026-12-18"
		return []candidatecur.Row{{Candidate: c, Currency: "USD", Slot: "option_candidates/short_put.us"}}
	}
	var wg sync.WaitGroup
	for i, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.InsertCandidatesIn(ctx, row("run-"+string(rune('a'+i)), t0.Add(time.Duration(i)*7*time.Second))); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var runs, rows int
	err := a.db.(pgDB).pool.QueryRow(ctx,
		`SELECT count(DISTINCT run_id), count(*) FROM candidates.option_candidate WHERE session_day = '2026-12-18'`).Scan(&runs, &rows)
	if err != nil || runs != 1 || rows != 1 {
		t.Fatalf("runs %d rows %d err %v, want one run of one row", runs, rows, err)
	}
	// a later trigger of the same slot is refused too, and another slot is not
	if n, err := b.InsertCandidatesIn(ctx, row("run-c", t0.Add(time.Hour))); err != nil || n != 0 {
		t.Fatalf("later trigger = %d, %v; want 0, nil", n, err)
	}
	other := row("run-d", t0.Add(time.Hour))
	other[0].Slot = "option_candidates/short_put.jp"
	if n, err := b.InsertCandidatesIn(ctx, other); err != nil || n != 1 {
		t.Fatalf("other slot = %d, %v; want 1, nil", n, err)
	}
}

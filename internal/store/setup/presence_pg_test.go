//go:build pg

package setup

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapviewstore"
	"github.com/andrewrong/optdesk/internal/store/observationpg"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

const presenceDay completeness.ObservationDay = "2026-11-02"

// presenceDB migrates a scratch database to the head and returns an administrator connection and its DSN.
func presenceDB(t *testing.T) (context.Context, *pgx.Conn, string) {
	t.Helper()
	ctx := context.Background()
	s := newScratch(t, true)
	if err := migrateLocked(ctx, t, s.openAs(t, testPassword), os.DirFS(migrationsDir), quietLog()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	dsn := adminDSN(t, s.db)
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	return ctx, c, dsn
}

// openObservation opens the observation store with its presence reader, as cmd/ot does.
func openObservation(ctx context.Context, t *testing.T, dsn string) *observationpg.Store {
	t.Helper()
	st, err := observationpg.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pr, err := presence.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pr.Close() })
	return st.WithPresence(pr)
}

func execAll(ctx context.Context, t *testing.T, c *pgx.Conn, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// connRows runs the statement of the presence reader on c.
func connRows(c *pgx.Conn) presence.Rows {
	return func(ctx context.Context, sql, from, to string) ([]presence.Row, error) {
		rs, err := c.Query(ctx, sql, from, to)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		var out []presence.Row
		for rs.Next() {
			var r presence.Row
			if err := rs.Scan(&r.Subject, &r.Day, &r.Source, &r.Value); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rs.Err()
	}
}

// seedRows writes one usable row of each dataset for presenceDay: INTU bar, USDJPY rate, account capture and value of
// alias main, and a DGS10 point. Every other subject has no row.
func seedRows(ctx context.Context, t *testing.T, c *pgx.Conn) {
	t.Helper()
	execAll(ctx, t, c,
		`INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
		 VALUES ('stock', 'INTU', 'USD', 'XNAS', 'XNYS', 'active', 0.01, 1, now())`,
		`INSERT INTO obs.price_bar (instrument_id, session_day, basis, open, high, low, close, volume, currency, source, received_at)
		 SELECT instrument_id, '2026-11-02', 'trades', 1, 2, 1, 2, 10, 'USD', 'ibkr', now() FROM master.instrument WHERE name = 'INTU'`,
		`INSERT INTO obs.fx_rate (pair, rate_day, rate, source, received_at) VALUES ('USDJPY', '2026-11-02', 150, 'ibkr_midpoint', now())`,
		`INSERT INTO account.capture (capture_id, alias, captured_at, session_day, status) VALUES ('c1', 'main', now(), '2026-11-02', 'ok')`,
		`INSERT INTO account.value (capture_id, alias, captured_at, session_day, tag, value, currency) VALUES ('c1', 'main', now(), '2026-11-02', 'NetLiquidation', 1, 'USD')`,
		`INSERT INTO obs.series_definition (series_id, unit) VALUES ('DGS10', 'percent') ON CONFLICT (series_id) DO NOTHING`,
		`INSERT INTO obs.series_point (series_id, observation_date, realtime_start, realtime_end, value, status, unit, published_at, source, source_revision)
		 VALUES ('DGS10', '2026-11-02', '2026-11-02', '9999-12-31', 4.1, 'present', 'percent', now(), 'fred', 'r1')`,
	)
}

// presentKeys are the (dataset, subject) pairs seedRows fills; missingKeys are expected by a contract and have no row.
var presentKeys = []completeness.Key{
	{Dataset: "obs.price_bar", Subject: "INTU", Day: presenceDay},
	{Dataset: "obs.fx_rate", Subject: "USDJPY", Day: presenceDay},
	{Dataset: "account.capture", Subject: "main", Day: presenceDay},
	{Dataset: "account.value", Subject: "main", Day: presenceDay},
	{Dataset: "obs.series_point", Subject: "DGS10", Day: presenceDay},
}

var missingKeys = []completeness.Key{
	{Dataset: "obs.price_bar", Subject: "NOROW", Day: presenceDay},
	{Dataset: "obs.fx_rate", Subject: "EURJPY", Day: presenceDay},
	{Dataset: "account.capture", Subject: "other", Day: presenceDay},
	{Dataset: "account.value", Subject: "other", Day: presenceDay},
	{Dataset: "obs.series_point", Subject: "DGS2", Day: presenceDay},
}

func contractOf(dataset string, subjects ...string) completeness.Contract {
	ss := make([]completeness.Subject, len(subjects))
	for i, s := range subjects {
		ss[i] = completeness.Subject{ID: s}
	}
	return completeness.Contract{
		Dataset: dataset, Currency: completeness.USD, Scope: completeness.ScopeMarket, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily,
			Start: presenceDay, Subjects: ss},
		Fetch: completeness.Fetch{Source: "ibkr", Backfillable: true}, Class: completeness.ClassBars,
	}
}

func presenceContracts() []completeness.Contract {
	var cs []completeness.Contract
	for i, k := range presentKeys {
		cs = append(cs, contractOf(k.Dataset, k.Subject, missingKeys[i].Subject))
	}
	return cs
}

// covers: A1
func TestPresenceAgreesAcrossConsumers(t *testing.T) {
	t.Parallel()
	ctx, c, dsn := presenceDB(t)
	seedRows(ctx, t, c)
	st := openObservation(ctx, t, dsn)
	cs := presenceContracts()
	states, err := reconcile.ContractGaps{Contracts: cs, Store: st}.KeyStates(ctx, contracts.Day(presenceDay))
	if err != nil {
		t.Fatal(err)
	}
	pages := gapviewstore.Reader{Contracts: cs, Store: st}
	reader := presence.New(connRows(c))
	for i, k := range presentKeys {
		m := missingKeys[i]
		got, err := reader.Lookup(ctx, k.Dataset, k.Subject, presenceDay)
		if err != nil || !got.Present {
			t.Errorf("%s %s: presence = %+v, %v; want present", k.Dataset, k.Subject, got, err)
		}
		if s := states[contracts.ExpectedKey{DatasetID: k.Dataset, SubjectKey: k.Subject}]; s != reconcile.KeyFilled {
			t.Errorf("%s %s: catch-up and job_gap state = %v; want filled", k.Dataset, k.Subject, s)
		}
		if s := states[contracts.ExpectedKey{DatasetID: m.Dataset, SubjectKey: m.Subject}]; s != reconcile.KeyOpen {
			t.Errorf("%s %s: catch-up and job_gap state = %v; want open", m.Dataset, m.Subject, s)
		}
		res, ok, err := pages.Dataset(ctx, k.Dataset, presenceDay, presenceDay)
		if err != nil || !ok {
			t.Fatalf("%s: data health = %v, %v", k.Dataset, ok, err)
		}
		if len(res.Gaps) != 1 || res.Gaps[0].Key.Subject != m.Subject {
			t.Errorf("%s: data health gaps = %+v; want only %s", k.Dataset, res.Gaps, m.Subject)
		}
	}
}

// covers: A2
func TestDoneRunWithoutRowsIsMissing(t *testing.T) {
	t.Parallel()
	ctx, c, dsn := presenceDB(t)
	execAll(ctx, t, c,
		`INSERT INTO ops.capture_run (run_id, session_day, dataset_id, subject_key, status, finished_at, returned_n, usable_n)
		 VALUES ('r1', '2026-11-02', 'obs.price_bar', 'NOROW', 'done', now(), 1, 1)`,
		`INSERT INTO ops.capture_present (session_day, dataset_id, subject_key, status) VALUES ('2026-11-02', 'obs.price_bar', 'NOROW', 'present')`,
	)
	got, err := presence.New(connRows(c)).Lookup(ctx, "obs.price_bar", "NOROW", presenceDay)
	if err != nil || got.Present {
		t.Fatalf("lookup = %+v, %v; want missing", got, err)
	}
	st := openObservation(ctx, t, dsn)
	states, err := reconcile.ContractGaps{Contracts: []completeness.Contract{contractOf("obs.price_bar", "NOROW")}, Store: st}.
		KeyStates(ctx, contracts.Day(presenceDay))
	if err != nil {
		t.Fatal(err)
	}
	if s := states[contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: "NOROW"}]; s != reconcile.KeyOpen {
		t.Errorf("state = %v; want open", s)
	}
}

// covers: A3
func TestFailedRunWithRowsIsPresent(t *testing.T) {
	t.Parallel()
	ctx, c, dsn := presenceDB(t)
	seedRows(ctx, t, c)
	execAll(ctx, t, c,
		`INSERT INTO ops.capture_run (run_id, session_day, dataset_id, subject_key, status, finished_at, error_code)
		 VALUES ('r1', '2026-11-02', 'obs.price_bar', 'INTU', 'failed', now(), 'timeout')`,
	)
	got, err := presence.New(connRows(c)).Lookup(ctx, "obs.price_bar", "INTU", presenceDay)
	if err != nil || !got.Present {
		t.Fatalf("lookup = %+v, %v; want present", got, err)
	}
	st := openObservation(ctx, t, dsn)
	states, err := reconcile.ContractGaps{Contracts: []completeness.Contract{contractOf("obs.price_bar", "INTU")}, Store: st}.
		KeyStates(ctx, contracts.Day(presenceDay))
	if err != nil {
		t.Fatal(err)
	}
	if s := states[contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: "INTU"}]; s != reconcile.KeyFilled {
		t.Errorf("state = %v; want filled, so nothing is requested", s)
	}
}

// covers: A4
func TestPresenceReportsSource(t *testing.T) {
	t.Parallel()
	ctx, c, _ := presenceDB(t)
	seedRows(ctx, t, c)
	r := presence.New(connRows(c))
	for _, tc := range []struct {
		key  completeness.Key
		want string
	}{
		{presentKeys[0], "ibkr"},
		{presentKeys[1], "ibkr_midpoint"},
		{presentKeys[4], "fred"},
	} {
		got, err := r.Lookup(ctx, tc.key.Dataset, tc.key.Subject, tc.key.Day)
		if err != nil || !got.Present || got.Source != tc.want {
			t.Errorf("%s %s: lookup = %+v, %v; want present from %q", tc.key.Dataset, tc.key.Subject, got, err, tc.want)
		}
	}
}

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// fakeRunStore is the run store of a test: it answers fixed rows and counts its writes and closes.
type fakeRunStore struct {
	runs      []runview.Row
	reasons   []runview.Reason
	notWired  []runview.Reason
	writes    atomic.Int32
	closed    atomic.Int32
	openedDSN string
}

func (f *fakeRunStore) RunsOn(context.Context, contracts.Day) ([]runview.Row, error) {
	return f.runs, nil
}

func (f *fakeRunStore) ReasonsOn(context.Context, contracts.Day) ([]runview.Reason, error) {
	return f.reasons, nil
}

func (f *fakeRunStore) NotWired(context.Context) ([]runview.Reason, error) { return f.notWired, nil }

func (f *fakeRunStore) ReplaceReasons(context.Context, contracts.Day, string, string, []runview.Reason) error {
	f.writes.Add(1)
	return nil
}

func (f *fakeRunStore) Close() error { f.closed.Add(1); return nil }

var _ ops.RunStore = (*fakeRunStore)(nil)

func opsTodayApp(t *testing.T, st *fakeRunStore) *app {
	t.Helper()
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	a.deps.openRuns = func(_ context.Context, dsn string) (ops.RunStore, error) {
		st.openedDSN = dsn
		return st, nil
	}
	return a
}

func opsTodayFixture() *fakeRunStore {
	fin := time.Date(2026, 11, 13, 11, 15, 0, 0, time.UTC)
	return &fakeRunStore{
		runs: []runview.Row{{SessionDay: "2026-11-13", Dataset: "master.option_list", Key: "preopen", Status: "ok",
			FinishedAt: fin, Returned: 4, Usable: 3}},
		notWired: []runview.Reason{{Day: runview.NotWiredDay, Dataset: runview.NotWiredDataset, Subject: "scheduler",
			Scope: "option_open_plan", Code: "not_wired", Detail: "OT_PG_DSN_OPTION_OPEN"}},
	}
}

func TestOpsTodayRouteRedirectsToDataHealth(t *testing.T) {
	t.Parallel()
	h := newSiteFixture(t).h
	for _, m := range []string{http.MethodGet, http.MethodHead} {
		rec := candidatesGet(t, h, m, "/"+siteOpsTodayRoute)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/data-health" {
			t.Errorf("%s: %d %q", m, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := candidatesGet(t, h, http.MethodPost, "/"+siteOpsTodayRoute); rec.Code == http.StatusFound {
		t.Errorf("POST redirected")
	}
}

func TestDataHealthCarriesOptionOpenBlock(t *testing.T) {
	t.Parallel()
	st := opsTodayFixture()
	a := opsTodayApp(t, st)
	var closers []io.Closer
	track := func(c io.Closer, err error) bool {
		if err != nil {
			return false
		}
		closers = append(closers, c)
		return true
	}
	v, ok := siteOpeners[siteOpsTodayKey](t.Context(), a, track)
	if !ok || v == nil || st.openedDSN != "postgres://pages" || len(closers) != 1 {
		t.Fatalf("opener: %v %v dsn %q closers %d", v, ok, st.openedDSN, len(closers))
	}
	clk := fakeClock{time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)}
	build := func(rd siteReaders) (struct {
		OptionOpen *struct{ Rows []map[string]any } `json:"option_open"`
		Gaps       []map[string]any
	}, string) {
		b, err := buildDataHealth(t.Context(), a, clk, "2026-11-13", rd)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			OptionOpen *struct{ Rows []map[string]any } `json:"option_open"`
			Gaps       []map[string]any
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m, string(b)
	}
	m, raw := build(siteReaders{ext: map[string]any{siteOpsTodayKey: v}})
	if m.OptionOpen == nil || len(m.OptionOpen.Rows) != 2 {
		t.Fatalf("payload %s", raw)
	}
	if r := m.OptionOpen.Rows[0]; r["dataset"] != "master.option_list" || r["key"] != "preopen" || r["usable_n"] != float64(3) {
		t.Errorf("run row %v", r)
	}
	if r := m.OptionOpen.Rows[1]; r["status"] != "not_wired" || r["key"] != "option_open_plan" || r["detail"] != "OT_PG_DSN_OPTION_OPEN" {
		t.Errorf("not_wired row %v", r)
	}
	bare, rawBare := build(siteReaders{})
	if bare.OptionOpen != nil || strings.Contains(rawBare, "option_open") || len(bare.Gaps) != len(m.Gaps) {
		t.Errorf("without a reader: %s (gaps %d, with reader %d)", rawBare, len(bare.Gaps), len(m.Gaps))
	}
	if st.writes.Load() != 0 {
		t.Fatalf("writes %d", st.writes.Load())
	}
}

func TestOpsTodaySiteIsReadOnly(t *testing.T) {
	t.Parallel()
	st := opsTodayFixture()
	a := opsTodayApp(t, st)
	v, ok := siteOpeners[siteOpsTodayKey](t.Context(), a, func(io.Closer, error) bool { return true })
	if !ok {
		t.Fatal("opener failed")
	}
	if _, writes := v.(runview.ReasonWriter); writes {
		t.Fatalf("the page reader %T can write reasons", v)
	}
}

// closeLedger is an opened ledger that closes runs: it records the call and answers a count.
type closeLedger struct {
	store.OpsLedger
	reason string
	now    time.Time
}

func (c *closeLedger) CloseRunning(_ context.Context, now time.Time, reason string) (int, error) {
	c.reason, c.now = reason, now
	return 2, nil
}
func (c *closeLedger) Close() error { return nil }

// plainLedger is an opened ledger that is no store.RunCloser.
type plainLedger struct{ store.OpsLedger }

func (plainLedger) Close() error { return nil }

func TestOpenLedgerWithReasonsForwardsCloseRunning(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	inner := &closeLedger{}
	a.deps.openLedger = func(context.Context, string) (store.OpsLedger, error) { return inner, nil }
	a.deps.openRuns = func(context.Context, string) (ops.RunStore, error) { return &fakeRunStore{}, nil }
	l, closeFn, err := openLedgerWithReasons(t.Context(), a.deps, "dsn")
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	rc, ok := l.(store.RunCloser)
	if !ok {
		t.Fatalf("%T is no store.RunCloser", l)
	}
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	n, err := rc.CloseRunning(t.Context(), now, "crashed")
	if err != nil || n != 2 || inner.reason != "crashed" || !inner.now.Equal(now) {
		t.Fatalf("n=%d err=%v inner=%+v", n, err, inner)
	}
}

func TestOpenLedgerWithReasonsCloseRunningErrorsWithoutRunCloser(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "")
	a.deps.openLedger = func(context.Context, string) (store.OpsLedger, error) { return plainLedger{}, nil }
	a.deps.openRuns = func(context.Context, string) (ops.RunStore, error) { return &fakeRunStore{}, nil }
	l, closeFn, err := openLedgerWithReasons(t.Context(), a.deps, "dsn")
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	rc, ok := l.(store.RunCloser)
	if !ok {
		t.Fatalf("%T is no store.RunCloser", l)
	}
	if _, err := rc.CloseRunning(t.Context(), time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC), "crashed"); err == nil {
		t.Fatal("CloseRunning of a ledger without it returned no error")
	}
}

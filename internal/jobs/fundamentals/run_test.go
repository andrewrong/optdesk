package fundamentals

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
)

type fakeClock struct{}

func (fakeClock) Now() time.Time { return time.Unix(0, 0) }

type fakeSource struct {
	facts []contracts.FundamentalFact
	err   error
	plans []sources.FactPlan
}

func (s *fakeSource) Fetch(_ context.Context, p sources.FactPlan) ([]contracts.FundamentalFact, error) {
	s.plans = append(s.plans, p)
	return s.facts, s.err
}

// insertOnlyWriter is a store.FactWriter with no upsert.
type insertOnlyWriter struct{ calls int }

func (w *insertOnlyWriter) InsertFacts(context.Context, []contracts.FundamentalFact) error {
	w.calls++
	return nil
}

// fakeWriter keys rows like the store: the eight-column key, a fact read differently replaces the stored one.
type fakeWriter struct {
	rows      map[string]contracts.FundamentalFact
	calls     int
	batches   [][]contracts.FundamentalFact
	writtenBy []string
	err       error
}

func (w *fakeWriter) InsertFacts(context.Context, []contracts.FundamentalFact) error {
	return errors.New("InsertFacts must not be called")
}

func (w *fakeWriter) UpsertFacts(_ context.Context, rows []contracts.FundamentalFact, writtenBy string) (fundkey.WriteCount, error) {
	w.calls++
	w.batches = append(w.batches, rows)
	w.writtenBy = append(w.writtenBy, writtenBy)
	if w.err != nil {
		return fundkey.WriteCount{}, w.err
	}
	if w.rows == nil {
		w.rows = map[string]contracts.FundamentalFact{}
	}
	for _, r := range rows {
		start := "0001-01-01"
		if r.PeriodStart != nil {
			start = fmt.Sprint(*r.PeriodStart)
		}
		k := fmt.Sprint(r.Source, "|", r.Subject, "|", r.DocID, "|", r.Taxonomy, "|", r.Concept, "|", r.Unit, "|", start, "|", r.PeriodEnd)
		w.rows[k] = r
	}
	return fundkey.WriteCount{}, nil
}

type kindErr struct{ kind contracts.ErrorKind }

func (e *kindErr) Error() string             { return "boom" }
func (e *kindErr) Kind() contracts.ErrorKind { return e.kind }

func fact(subject, concept string) contracts.FundamentalFact {
	return contracts.FundamentalFact{
		Source: "sec", Subject: subject, DocID: "0001", Taxonomy: "us-gaap",
		Concept: concept, Unit: "USD", Value: "1",
	}
}

func entry(issuer, market, symbol string) jobs.WatchEntry {
	return jobs.WatchEntry{Issuer: issuer, Market: market, Contract: broker.Contract{Symbol: symbol}}
}

func build(t *testing.T, src sources.FactSource, w store.FactWriter, entries ...jobs.WatchEntry) contracts.Job {
	t.Helper()
	j, err := New(src, w, entries, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestPlanOneKeyPerCik(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{},
		entry("cik:0000789019", "US", "MSFT"),
		entry("cik:0000320193", "US", "AAPL"),
		entry("cik:0000111111", "JP", "X"),
		entry("edinet:E01", "US", "Y"),
		entry("", "US", "Z"),
	)
	keys, hash, err := j.Plan(context.Background(), "2026-11-05")
	if err != nil || hash == "" {
		t.Fatalf("hash %q err %v", hash, err)
	}
	want := []contracts.ExpectedKey{
		{DatasetID: "obs.fundamental_fact", SubjectKey: "cik:0000320193"},
		{DatasetID: "obs.fundamental_fact", SubjectKey: "cik:0000789019"},
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v", keys)
	}
	_, other, _ := j.Plan(context.Background(), "2026-11-06")
	if other == hash {
		t.Fatal("hash ignores the day")
	}
	j2 := build(t, &fakeSource{}, &fakeWriter{}, entry("cik:0000320193", "US", "AAPL"))
	_, h2, _ := j2.Plan(context.Background(), "2026-11-05")
	if h2 == hash {
		t.Fatal("hash ignores the issuers")
	}
}

func TestNoCikSkippedAndNamed(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{},
		entry("cik:0000320193", "US", "AAPL"),
		entry("", "US", "NOCIK"),
		entry("sec:123", "US", "ODD"),
	)
	want := []FundamentalsSkip{{Subject: "NOCIK", Reason: "no_cik"}, {Subject: "sec:123", Reason: "no_cik"}}
	got := j.(FundamentalsSkips).Skipped()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped = %v", got)
	}
}

func TestEdinetSkippedWhileNil(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{}, entry("edinet:E01234", "US", "SONY"), entry("cik:0000320193", "US", "AAPL"))
	want := []FundamentalsSkip{{Subject: "edinet:E01234", Reason: "edinet_not_fetched"}}
	if got := j.(FundamentalsSkips).Skipped(); !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped = %v", got)
	}
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	if len(keys) != 1 || keys[0].SubjectKey != "cik:0000320193" {
		t.Fatalf("keys = %v", keys)
	}
}

func TestRunTwiceSendsTheSameFactsAgain(t *testing.T) {
	t.Parallel()
	src := &fakeSource{facts: []contracts.FundamentalFact{fact("cik:0000320193", "Revenues"), fact("cik:0000320193", "Assets")}}
	w := &fakeWriter{}
	j := build(t, src, w, entry("cik:0000320193", "US", "AAPL"))
	ctx := context.Background()
	keys, _, _ := j.Plan(ctx, "2026-11-05")
	res := j.Run(ctx, "2026-11-05", keys)
	if res.Err != nil || res.Returned != 2 || res.Usable != 2 || len(w.rows) != 2 {
		t.Fatalf("result %+v rows %d", res, len(w.rows))
	}
	if len(src.plans) != 1 || src.plans[0].From != "" || src.plans[0].To != "2026-11-05" ||
		!reflect.DeepEqual(src.plans[0].Subjects, []string{"cik:0000320193"}) {
		t.Fatalf("plan = %+v", src.plans)
	}
	j.Run(ctx, "2026-11-05", keys)
	if len(w.rows) != 2 || w.calls != 2 || !reflect.DeepEqual(w.batches[0], w.batches[1]) {
		t.Fatalf("second run left %d rows after %d calls, batches %v", len(w.rows), w.calls, w.batches)
	}
}

func TestRunFetchesWithNoFromBound(t *testing.T) {
	t.Parallel()
	src := &fakeSource{facts: []contracts.FundamentalFact{fact("cik:0000320193", "Revenues")}}
	j := build(t, src, &fakeWriter{}, entry("cik:0000320193", "US", "AAPL"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	j.Run(context.Background(), "2026-11-05", keys)
	if len(src.plans) != 1 || src.plans[0].From != "" || src.plans[0].To != "2026-11-05" {
		t.Fatalf("plans = %+v", src.plans)
	}
}

func TestRunTwiceSameRowsNoDuplicate(t *testing.T) {
	t.Parallel()
	src := &fakeSource{facts: []contracts.FundamentalFact{fact("cik:0000320193", "Revenues"), fact("cik:0000320193", "Assets")}}
	w := &fakeWriter{}
	j := build(t, src, w, entry("cik:0000320193", "US", "AAPL"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	j.Run(context.Background(), "2026-11-05", keys)
	first := map[string]contracts.FundamentalFact{}
	maps.Copy(first, w.rows)
	j.Run(context.Background(), "2026-11-05", keys)
	if len(w.rows) != 2 || !reflect.DeepEqual(w.rows, first) {
		t.Fatalf("rows after second run = %v, first %v", w.rows, first)
	}
}

func TestRunWithoutUpserterIsRetryable(t *testing.T) {
	t.Parallel()
	src := &fakeSource{facts: []contracts.FundamentalFact{fact("cik:0000320193", "Revenues")}}
	w := &insertOnlyWriter{}
	j := build(t, src, w, entry("cik:0000320193", "US", "AAPL"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	res := j.Run(context.Background(), "2026-11-05", keys)
	var te contracts.TypedError
	if !errors.As(res.Err, &te) || te.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), "UpsertFacts") {
		t.Fatalf("err %v", res.Err)
	}
	if w.calls != 0 {
		t.Fatal("inserted without an upserter")
	}
}

func TestRunSendsAllFactsInOneCallWithWrittenBy(t *testing.T) {
	t.Parallel()
	facts := []contracts.FundamentalFact{fact("cik:0000320193", "Revenues"), fact("cik:0000789019", "Assets"), fact("cik:0000789019", "Revenues")}
	w := &fakeWriter{}
	j := build(t, &fakeSource{facts: facts}, w, entry("cik:0000320193", "US", "AAPL"), entry("cik:0000789019", "US", "MSFT"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	res := j.Run(context.Background(), "2026-11-05", keys)
	if res.Err != nil || res.Returned != 3 || res.Usable != 3 {
		t.Fatalf("result %+v", res)
	}
	if w.calls != 1 || !reflect.DeepEqual(w.batches[0], facts) || w.writtenBy[0] != "fundamentals:2026-11-05" {
		t.Fatalf("calls %d batches %v writtenBy %v", w.calls, w.batches, w.writtenBy)
	}
}

func TestEmptyFetchMakesNoCall(t *testing.T) {
	t.Parallel()
	w := &fakeWriter{}
	j := build(t, &fakeSource{}, w, entry("cik:0000320193", "US", "AAPL"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	res := j.Run(context.Background(), "2026-11-05", keys)
	if res.Err != nil || res.Returned != 0 || w.calls != 0 {
		t.Fatalf("result %+v calls %d", res, w.calls)
	}
}

func TestFetchErrorKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	keys := []contracts.ExpectedKey{{DatasetID: "obs.fundamental_fact", SubjectKey: "cik:0000320193"}}
	for _, tc := range []struct {
		err  error
		want contracts.ErrorKind
	}{
		{errors.New("plain"), contracts.Permanent},
		{&kindErr{contracts.Retryable}, contracts.Retryable},
	} {
		w := &fakeWriter{}
		j := build(t, &fakeSource{err: tc.err}, w, entry("cik:0000320193", "US", "AAPL"))
		res := j.Run(ctx, "2026-11-05", keys)
		var te contracts.TypedError
		if !errors.As(res.Err, &te) || te.Kind() != tc.want {
			t.Fatalf("err %v want %s", res.Err, tc.want)
		}
		if w.calls != 0 {
			t.Fatal("wrote after a failed fetch")
		}
	}
}

func TestWriterErrorRetryable(t *testing.T) {
	t.Parallel()
	src := &fakeSource{facts: []contracts.FundamentalFact{fact("cik:0000320193", "Revenues")}}
	j := build(t, src, &fakeWriter{err: errors.New("db down")}, entry("cik:0000320193", "US", "AAPL"))
	keys, _, _ := j.Plan(context.Background(), "2026-11-05")
	res := j.Run(context.Background(), "2026-11-05", keys)
	var te contracts.TypedError
	if !errors.As(res.Err, &te) || te.Kind() != contracts.Retryable || res.Usable != 0 || res.Returned != 1 {
		t.Fatalf("result %+v", res)
	}
}

func TestEmbeddedManifest(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{})
	if j.ID() != "fundamentals" {
		t.Fatalf("id %q", j.ID())
	}
	fj := j.(*job)
	if fj.m.Version != 1 || fj.m.LookbackDays != 14 {
		t.Fatalf("manifest %+v", fj.m)
	}
	cal, open, closeOff := fj.Window()
	if cal != "XNYS" || open != 0 || closeOff != 96*time.Hour {
		t.Fatalf("window %s %v %v", cal, open, closeOff)
	}
	c, anchor, zone, _ := fj.Schedule()
	if c != "XNYS" || anchor != "time" || zone != "America/New_York" || fj.RunBound() <= 0 {
		t.Fatalf("schedule %s %s %s", c, anchor, zone)
	}
	if _, err := New(nil, &fakeWriter{}, nil, fakeClock{}); err == nil {
		t.Fatal("nil source accepted")
	}
	_, err := parseManifest([]byte("id = \"x\"\nlookback_days = 3\n[window]\nrule = \"after_close\"\n[schedule]\ncalendar = \"XNYS\"\nanchor = \"time\"\n"))
	if err == nil || err.Error() != "fundamentals: manifest: schedule.zone is required for the time anchor" {
		t.Fatalf("time anchor without zone: %v", err)
	}
}

func TestEdinetJPEntrySkippedAndNamed(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{},
		entry("edinet:E01777", "JP", "SONY"),
		entry("cik:0000320193", "US", "AAPL"))
	want := []FundamentalsSkip{{Subject: "edinet:E01777", Reason: "edinet_not_fetched"}}
	if got := j.(FundamentalsSkips).Skipped(); !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped = %v, want %v", got, want)
	}
}

func TestJPEntryWithoutIssuerNamed(t *testing.T) {
	t.Parallel()
	j := build(t, &fakeSource{}, &fakeWriter{}, entry("", "JP", "7203"))
	want := []FundamentalsSkip{{Subject: "7203", Reason: "no_cik"}}
	if got := j.(FundamentalsSkips).Skipped(); !reflect.DeepEqual(got, want) {
		t.Fatalf("skipped = %v, want %v", got, want)
	}
}

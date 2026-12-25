package ivhistory

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

func fixed(bars ...broker.Bar) *fakeHistory {
	return &fakeHistory{answer: func(broker.BarQuery) ([]broker.Bar, error) { return bars, nil }}
}

func storedOk(name, d, v string) contracts.ReadingRecord {
	return contracts.ReadingRecord{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: name, Day: day(d), State: "ok", Value: &v}
}

func byDay(st *memReadings) map[string]contracts.ReadingRecord {
	m := map[string]contracts.ReadingRecord{}
	for _, r := range st.rows {
		m[r.Day.Format(dayLayout)] = r
	}
	return m
}

func TestBootstrapAsks400Days(t *testing.T) {
	t.Parallel()
	h := fixed(bar("2026-11-09", "0.28"))
	// a reading of 366 days ago is outside the last 365 days
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2025-11-08", "0.20")}}
	j := build(t, h, st, "AAA")
	if res := j.Run(context.Background(), runDay, keysOf("AAA")); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(h.queries) != 1 || h.queries[0].DurationDays != 400 || h.queries[0].Kind != broker.BarOptionImpliedVol ||
		h.queries[0].Contract.Symbol != "AAA" {
		t.Fatalf("queries %+v", h.queries)
	}
}

func TestLaterRunAsks5Days(t *testing.T) {
	t.Parallel()
	h := fixed(bar("2026-11-09", "0.28"))
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-06", "0.20")}}
	j := build(t, h, st, "AAA")
	if res := j.Run(context.Background(), runDay, keysOf("AAA")); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(h.queries) != 1 || h.queries[0].DurationDays != 5 {
		t.Fatalf("queries %+v", h.queries)
	}
}

func TestStoresOneReadingPerBar(t *testing.T) {
	t.Parallel()
	h := fixed(bar("2026-11-05", "0.31"), bar("2026-11-06", "0.3"), bar("2026-11-09", "0.28"))
	st := &memReadings{}
	j := build(t, h, st, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err != nil || len(st.rows) != 3 {
		t.Fatalf("result %+v rows %d", res, len(st.rows))
	}
	for _, s := range st.rows {
		if s.Rev != 1 {
			t.Fatalf("rev %d of %+v", s.Rev, s)
		}
	}
	r := byDay(st)["2026-11-09"]
	if r.Name != "market.iv_ibkr" || r.Version != 1 || r.SubjectKind != "underlying" || r.Subject != "AAA" ||
		string(r.Origin) != "ibkr" || string(r.Unit) != "decimal" || string(r.State) != "ok" || r.Value == nil || *r.Value != "0.28" ||
		len(r.Inputs) != 1 || r.Inputs[0].InputTable != "ibkr.bars" || r.Inputs[0].Keys[0] != "AAA|2026-11-09" ||
		!r.RecordedAt.Equal(fakeClock{}.Now()) {
		t.Fatalf("reading %+v", r)
	}
}

func TestMissingBarOfDayIsNoInput(t *testing.T) {
	t.Parallel()
	for name, bars := range map[string][]broker.Bar{
		"empty answer":   nil,
		"older bar only": {bar("2026-11-06", "0.30")},
	} {
		st := &memReadings{}
		j := build(t, fixed(bars...), st, "AAA")
		if res := j.Run(context.Background(), runDay, keysOf("AAA")); res.Err != nil {
			t.Fatal(name, res.Err)
		}
		r, ok := byDay(st)["2026-11-09"]
		if !ok || string(r.State) != "missing_input" || r.Value != nil || r.ReasonCode == nil || *r.ReasonCode != 1 {
			t.Fatalf("%s: reading %+v", name, r)
		}
	}
}

func TestBadCloseIsBadInput(t *testing.T) {
	t.Parallel()
	for _, closeVal := range []string{"0", "11", "x"} {
		st := &memReadings{}
		j := build(t, fixed(bar("2026-11-09", closeVal)), st, "AAA")
		if res := j.Run(context.Background(), runDay, keysOf("AAA")); res.Err != nil || res.Usable != 0 {
			t.Fatalf("%s: %+v", closeVal, res)
		}
		r := byDay(st)["2026-11-09"]
		if string(r.State) != "missing_input" || r.Value != nil || r.ReasonCode == nil || *r.ReasonCode != 5 {
			t.Fatalf("%s: reading %+v", closeVal, r)
		}
	}
}

func TestRerunInsertsNothingNew(t *testing.T) {
	t.Parallel()
	h := fixed(bar("2026-11-06", "0.30"), bar("2026-11-09", "0.28"))
	st := &memReadings{}
	j := build(t, h, st, "AAA")
	j.Run(context.Background(), runDay, keysOf("AAA"))
	first := len(st.rows)
	j.Run(context.Background(), runDay, keysOf("AAA"))
	if first != 2 || len(st.rows) != first {
		t.Fatalf("rows %d then %d", first, len(st.rows))
	}
	if h.queries[1].DurationDays != 5 {
		t.Fatalf("second run asked %d days", h.queries[1].DurationDays)
	}
}

func TestLateBarReplacesMissingMarker(t *testing.T) {
	t.Parallel()
	answer := []broker.Bar{bar("2026-11-06", "0.30")}
	h := &fakeHistory{answer: func(broker.BarQuery) ([]broker.Bar, error) { return answer, nil }}
	st := &memReadings{}
	j := build(t, h, st, "AAA")
	j.Run(context.Background(), runDay, keysOf("AAA"))
	answer = []broker.Bar{bar("2026-11-06", "0.30"), bar("2026-11-09", "0.28")}
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	r := byDay(st)["2026-11-09"]
	if res.Usable != 1 || r.Rev != 2 || string(r.State) != "ok" {
		t.Fatalf("result %+v reading %+v", res, r)
	}
	if len(st.rows) != 2 {
		t.Fatalf("the marker is replaced, rows: %+v", st.rows)
	}
}

func TestRunWithoutUpsertIsRetryable(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j, err := New(fixed(bar("2026-11-09", "0.28")), st, plainWriter{st}, []jobs.WatchEntry{entry("AAA")}, text, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), "UpsertReadings") || len(st.rows) != 0 {
		t.Fatalf("result %+v rows %d", res, len(st.rows))
	}
}

func TestStoredMissingOfDayIsReplacedInUpsert(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	mk := contracts.ReadingRecord{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: "AAA", Day: day("2026-11-09"), State: "missing_input", Rev: 1}
	st.rows = []contracts.ReadingRecord{storedOk("AAA", "2026-11-06", "0.30"), mk}
	j := build(t, fixed(bar("2026-11-06", "0.30"), bar("2026-11-09", "0.28")), st, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err != nil || res.Usable != 1 || len(st.calls) != 1 || len(st.calls[0]) != 1 {
		t.Fatalf("result %+v calls %+v", res, st.calls)
	}
	if r := st.calls[0][0]; r.Day.Format(dayLayout) != "2026-11-09" || string(r.State) != "ok" || r.Rev != 2 {
		t.Fatalf("sent %+v", r)
	}
}

func TestStoredOkIsNotSentAgain(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	st.rows = []contracts.ReadingRecord{storedOk("AAA", "2026-11-06", "0.30"), storedOk("AAA", "2026-11-09", "0.28")}
	j := build(t, fixed(bar("2026-11-06", "0.30"), bar("2026-11-09", "0.28")), st, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err != nil || res.Usable != 1 || len(st.calls) != 0 {
		t.Fatalf("result %+v calls %+v", res, st.calls)
	}
}

func TestRunWritesAllKeysInOneCall(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, fixed(bar("2026-11-09", "0.28")), st, "AAA", "BBB")
	res := j.Run(context.Background(), runDay, keysOf("AAA", "BBB"))
	if res.Err != nil || res.Usable != 2 || len(st.calls) != 1 || len(st.calls[0]) != 2 {
		t.Fatalf("result %+v calls %+v", res, st.calls)
	}
}

func TestRunRepeatedBarDayKeepsLastBar(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, fixed(bar("2026-11-09", "0.20"), bar("2026-11-09", "0.28")), st, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err != nil || res.Usable != 1 || len(st.calls) != 1 || len(st.calls[0]) != 1 {
		t.Fatalf("result %+v calls %+v", res, st.calls)
	}
	if r := st.calls[0][0]; r.Value == nil || *r.Value != "0.28" {
		t.Fatalf("sent %+v", r)
	}
}

func TestFirstRunHasNoRevZero(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, fixed(bar("2026-11-09", "0.28")), st, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("AAA"))
	if res.Err != nil || res.Usable != 1 {
		t.Fatalf("result %+v", res)
	}
}

func TestOneKeyFailureDoesNotStopOthers(t *testing.T) {
	t.Parallel()
	h := &fakeHistory{answer: func(q broker.BarQuery) ([]broker.Bar, error) {
		if q.Contract.Symbol == "AAA" {
			return nil, retryable{}
		}
		return []broker.Bar{bar("2026-11-09", "0.28")}, nil
	}}
	st := &memReadings{}
	j := build(t, h, st, "AAA", "BBB")
	res := j.Run(context.Background(), runDay, keysOf("AAA", "BBB"))
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || res.Usable != 1 || len(st.rows) != 1 {
		t.Fatalf("result %+v rows %d", res, len(st.rows))
	}
}

func TestUnknownKeyIsPermanent(t *testing.T) {
	t.Parallel()
	j := build(t, fixed(), &memReadings{}, "AAA")
	res := j.Run(context.Background(), runDay, keysOf("ZZZ"))
	if res.Err == nil || res.Err.Kind() != contracts.Permanent {
		t.Fatalf("result %+v", res)
	}
}

const noData162 = "broker error 162: Historical Market Data Service error message:" +
	"HMDS query returned no data: X.T@SMART Option_Implied_Volatility"

// noDataErr is the answer of the broker client that says there is no data.
type noDataErr struct{ text string }

func (e noDataErr) Error() string           { return "broker: bars: Unknown: " + e.text }
func (noDataErr) Kind() contracts.ErrorKind { return contracts.Retryable }
func (e noDataErr) NoDataText() string      { return e.text }

func noDataFor(sym string, errText string) *fakeHistory {
	return &fakeHistory{answer: func(q broker.BarQuery) ([]broker.Bar, error) {
		if q.Contract.Symbol == sym {
			if errText == noData162 {
				return nil, noDataErr{errText}
			}
			return nil, newErr(contracts.Permanent, "%s", errText)
		}
		return []broker.Bar{bar("2026-11-09", "0.28")}, nil
	}}
}

func TestNoDataAnswerIsNoInput(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, noDataFor("XXX", noData162), st, "XXX", "BBB")
	res := j.Run(context.Background(), runDay, keysOf("XXX", "BBB"))
	if res.Err != nil || res.Returned != 2 || res.Usable != 1 || len(st.rows) != 2 {
		t.Fatalf("result %+v rows %d", res, len(st.rows))
	}
	for _, r := range st.rows {
		switch r.Subject {
		case "XXX":
			if string(r.State) != "missing_input" || r.ReasonCode == nil || *r.ReasonCode != 1 || r.Day.Format(dayLayout) != "2026-11-09" {
				t.Fatalf("XXX reading %+v", r)
			}
		case "BBB":
			if string(r.State) != "ok" {
				t.Fatalf("BBB reading %+v", r)
			}
		}
	}
}

func TestNoDataRerunStoresNothingNew(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, noDataFor("XXX", noData162), st, "XXX")
	j.Run(context.Background(), runDay, keysOf("XXX"))
	first := len(st.rows)
	res := j.Run(context.Background(), runDay, keysOf("XXX"))
	if first != 1 || len(st.rows) != first || (res.Err != nil && res.Err.Kind() != contracts.NoValue) {
		t.Fatalf("rows %d then %d, result %+v", first, len(st.rows), res)
	}
}

func TestOtherBrokerErrorStaysFailed(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, noDataFor("XXX", "broker error 200"), st, "XXX")
	res := j.Run(context.Background(), runDay, keysOf("XXX"))
	if res.Err == nil || res.Err.Kind() != contracts.Permanent || len(st.rows) != 0 {
		t.Fatalf("result %+v rows %d", res, len(st.rows))
	}
}

// covers: A3
func TestIvFailureIsNotNoValue(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"no permission": "broker error 162: Historical Market Data Service error message:No market data permissions",
		"cancelled":     "broker error 162: Historical Market Data Service error message:API historical data query cancelled",
	} {
		h := &fakeHistory{answer: func(broker.BarQuery) ([]broker.Bar, error) {
			return nil, newErr(contracts.Retryable, "%s", text)
		}}
		st := &memReadings{}
		res := build(t, h, st, "AAA").Run(context.Background(), runDay, keysOf("AAA"))
		if res.Err == nil || res.Err.Kind() != contracts.Retryable || res.Returned != 0 || len(st.rows) != 0 {
			t.Fatalf("%s: result %+v rows %+v", name, res, st.rows)
		}
	}
}

// covers: A5
func TestIvNoDataKeepsBrokerText(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := build(t, noDataFor("XXX", noData162), st, "XXX")
	res := j.Run(context.Background(), runDay, keysOf("XXX"))
	if res.Err == nil || res.Err.Kind() != contracts.NoValue || res.Returned != 1 || len(st.rows) != 1 {
		t.Fatalf("result %+v rows %+v", res, st.rows)
	}
	// the runner writes this into the run record of a no_value run
	var reason interface {
		error
		ReasonCode() string
	}
	if !errors.As(res.Err, &reason) || reason.ReasonCode() != noData162 {
		t.Fatalf("run reason of %v, want %q", res.Err, noData162)
	}
}

// A day whose market is not closed yet was not asked, so "no data" for the days before it says nothing of it.
func TestIvNoDataBeforeCloseDoesNotEndDay(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	e := entry("XXX")
	e.Contract.Currency = "USD"
	j, err := New(noDataFor("XXX", noData162), st, st, []jobs.WatchEntry{e}, text, nyClock{nyAt(t, "2026-11-24 15:00")})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-11-24", keysOf("XXX"))
	if res.Err != nil || len(st.rows) != 0 {
		t.Fatalf("result %+v rows %+v", res, st.rows)
	}
}

func runOne(t *testing.T, st *memReadings, d contracts.Day) broker.BarQuery {
	t.Helper()
	h := fixed(bar(string(d), "0.28"))
	j := build(t, h, st, "AAA")
	if res := j.Run(context.Background(), d, keysOf("AAA")); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(h.queries) != 1 {
		t.Fatalf("queries %+v", h.queries)
	}
	return h.queries[0]
}

func TestRunPastDaySetsEnd(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-02", "0.20")}}
	if q := runOne(t, st, "2026-11-05"); q.End != "2026-11-05" {
		t.Fatalf("past day End %q", q.End)
	}
	if q := runOne(t, &memReadings{rows: st.rows}, runDay); q.End != "" {
		t.Fatalf("today End %q", q.End)
	}
}

func TestRunAsksOnlyTheGap(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-10-30", "0.20")}}
	q := runOne(t, st, "2026-11-05")
	if q.DurationDays != 6 || q.End != "2026-11-05" {
		t.Fatalf("query %+v", q)
	}
}

func TestRunNoOkReadingAsksBackfill(t *testing.T) {
	t.Parallel()
	if q := runOne(t, &memReadings{}, "2026-11-05"); q.DurationDays != 400 {
		t.Fatalf("query %+v", q)
	}
}

func TestRunRepairsStoredMissingDay(t *testing.T) {
	t.Parallel()
	mk := contracts.ReadingRecord{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: "AAA", Day: day("2026-11-04"), State: "missing_input", Rev: 1}
	st := &memReadings{rows: []contracts.ReadingRecord{
		storedOk("AAA", "2026-10-20", "0.20"), mk, storedOk("AAA", "2026-11-06", "0.30")}}
	q := runOne(t, st, "2026-11-04")
	if q.DurationDays != 15 || q.End != "2026-11-04" {
		t.Fatalf("query %+v", q)
	}
}

// nyClock is a clock fixed at a New York wall time.
type nyClock struct{ t time.Time }

func (c nyClock) Now() time.Time { return c.t }

func nyAt(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	tm, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

// runAt runs one name of the given currency for 2026-11-24 with the clock at the New York time at.
func runAt(t *testing.T, ccy, at string, st *memReadings, bars ...broker.Bar) (*fakeHistory, contracts.JobResult) {
	t.Helper()
	h := fixed(bars...)
	e := entry("AAA")
	e.Contract.Currency = ccy
	j, err := New(h, st, st, []jobs.WatchEntry{e}, text, nyClock{nyAt(t, at)})
	if err != nil {
		t.Fatal(err)
	}
	return h, j.Run(context.Background(), "2026-11-24", keysOf("AAA"))
}

func TestRunKeyUSTodayBeforeCloseNoGapSendsNothing(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-23", "0.20")}}
	h, res := runAt(t, "USD", "2026-11-24 15:00", st)
	if res.Err != nil || len(h.queries) != 0 || len(st.rows) != 1 {
		t.Fatalf("res %+v queries %+v rows %d", res, h.queries, len(st.rows))
	}
}

func TestRunKeyUSTodayBeforeCloseAsksEarlierGapOnly(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-19", "0.20")}}
	h, res := runAt(t, "USD", "2026-11-24 15:00", st, bar("2026-11-20", "0.21"), bar("2026-11-24", "0.30"))
	if res.Err != nil || len(h.queries) != 1 || h.queries[0].End != "2026-11-23" {
		t.Fatalf("res %+v queries %+v", res, h.queries)
	}
	got := byDay(st)
	if _, ok := got["2026-11-24"]; ok {
		t.Fatalf("a row for today: %+v", got)
	}
	if _, ok := got["2026-11-20"]; !ok {
		t.Fatalf("no reading of the earlier day: %+v", got)
	}
}

func TestRunKeyUSTodayAfterCloseUnchanged(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-23", "0.20")}}
	h, res := runAt(t, "USD", "2026-11-24 16:30", st, bar("2026-11-24", "0.30"))
	if res.Err != nil || len(h.queries) != 1 || h.queries[0].End != "" {
		t.Fatalf("res %+v queries %+v", res, h.queries)
	}
	if r, ok := byDay(st)["2026-11-24"]; !ok || !isOk(r) {
		t.Fatalf("no ok reading of today: %+v", byDay(st))
	}
}

func TestRunKeyNonUSTodayUnchanged(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("AAA", "2026-11-23", "0.20")}}
	h, res := runAt(t, "HKD", "2026-11-24 15:00", st, bar("2026-11-24", "0.30"))
	if res.Err != nil || len(h.queries) != 1 || h.queries[0].End != "" {
		t.Fatalf("res %+v queries %+v", res, h.queries)
	}
}

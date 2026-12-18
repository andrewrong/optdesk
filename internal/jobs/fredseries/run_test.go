package fredseries

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
)

type fakeClock struct{}

func (fakeClock) Now() time.Time { return time.Unix(0, 0) }

type fakeSource struct {
	results []fetchResult
	plans   []sources.FetchPlan
}

type fetchResult struct {
	points []contracts.SeriesPoint
	err    error
}

func (s *fakeSource) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	s.plans = append(s.plans, p)
	if len(s.results) == 0 {
		return nil, nil
	}
	r := s.results[0]
	s.results = s.results[1:]
	return r.points, r.err
}

// fakeWriter is a store.SeriesWriter with the optional upsert method.
type fakeWriter struct {
	calls     [][]contracts.SeriesPoint
	writtenBy []string
}

func (w *fakeWriter) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error {
	return errors.New("fakeWriter: insert must not be used")
}

func (w *fakeWriter) UpsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, writtenBy string) (seriesdef.WriteCount, error) {
	w.calls = append(w.calls, rows)
	w.writtenBy = append(w.writtenBy, writtenBy)
	return seriesdef.WriteCount{Written: len(rows)}, nil
}

// insertOnlyWriter has no upsert method.
type insertOnlyWriter struct{ calls int }

func (w *insertOnlyWriter) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error {
	w.calls++
	return nil
}

type kindErr struct{ kind contracts.ErrorKind }

func (e *kindErr) Error() string             { return "boom" }
func (e *kindErr) Kind() contracts.ErrorKind { return e.kind }

func val(v float64) contracts.SeriesPoint {
	return contracts.SeriesPoint{SeriesID: "DGS10", Status: "present", Value: &v}
}

// valOn is a valued DGS10 point observed on day.
func valOn(v float64, day string) contracts.SeriesPoint {
	p := val(v)
	d, _ := time.Parse("2006-01-02", day)
	p.ObservationDate = types.SerializableDate{Time: d}
	return p
}

var keys = []contracts.ExpectedKey{{DatasetID: "obs.series_point", SubjectKey: "DGS10"}}

func TestRunWritesOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	day := contracts.Day("2026-11-05")
	points := []contracts.SeriesPoint{valOn(4.1, "2026-11-05"), {SeriesID: "DGS10", Status: "no_value"}}

	src := &fakeSource{results: []fetchResult{{points: points}}}
	w := &fakeWriter{}
	j, err := New(src, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(ctx, day, keys)
	if res.Err != nil || res.Returned != 2 || res.Usable != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(w.calls) != 1 || len(w.calls[0]) != 2 {
		t.Fatalf("calls = %v", w.calls)
	}
	got := w.calls[0][1]
	if got.Value != nil || got.Status != "no_value" {
		t.Fatalf("no_value point = %+v", got)
	}
	if *w.calls[0][0].Value != 4.1 {
		t.Fatal("value changed")
	}
	p := src.plans[0]
	if len(p.SeriesIDs) != 1 || p.SeriesIDs[0] != "DGS10" || p.From != day || p.To != day {
		t.Fatalf("plan = %+v", p)
	}

	// A Retryable error comes back as the same value and nothing is written.
	rerr := &kindErr{kind: contracts.Retryable}
	src2 := &fakeSource{results: []fetchResult{{err: rerr}}}
	w2 := &fakeWriter{}
	j2, _ := New(src2, w2, fakeClock{})
	res = j2.Run(ctx, day, keys)
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || !errors.Is(res.Err, rerr) {
		t.Fatalf("err = %v", res.Err)
	}
	if res.Err != contracts.TypedError(rerr) {
		t.Fatal("error is not the same value")
	}
	if len(w2.calls) != 0 {
		t.Fatal("written after error")
	}
}

func TestPlanLateRunRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	day := contracts.Day("2026-11-05")
	fc := clockwork.NewFakeClock()
	var clk clock.Clock = fc

	src := &fakeSource{results: []fetchResult{
		{err: &kindErr{kind: contracts.Retryable}},
		{points: []contracts.SeriesPoint{valOn(4.2, "2026-11-05")}},
	}}
	w := &fakeWriter{}
	j, err := New(src, w, clk)
	if err != nil {
		t.Fatal(err)
	}
	ks, _, err := j.Plan(ctx, day)
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(ctx, day, ks); res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("first run = %+v", res)
	}
	fc.Advance(24 * time.Hour)
	if res := j.Run(ctx, day, ks); res.Err != nil || res.Returned != 1 || res.Usable != 1 {
		t.Fatalf("second run = %+v", res)
	}
	if len(w.calls) != 1 {
		t.Fatalf("writes = %d", len(w.calls))
	}
}

func keysOf(ids ...string) []contracts.ExpectedKey {
	out := make([]contracts.ExpectedKey, 0, len(ids))
	for _, id := range ids {
		out = append(out, contracts.ExpectedKey{DatasetID: "obs.series_point", SubjectKey: id})
	}
	return out
}

var (
	plainIDs = []string{"DGS10", "DGS3MO", "RVXCLS", "SP500", "VIXCLS", "VXNCLS", "VXVCLS"}
	longIDs  = []string{"A191RL1Q225SBEA", "CPIAUCNS", "DFEDTARL", "DFEDTARU", "IRLTLT01JPM156N", "JTSJOL", "NFCI", "PAYEMS", "PCEPI",
		"PPIFID", "RPONTTLD", "RSAFS", "STLFSI4", "TLAACBW027SBOG", "WLCFLPCL", "WLFN", "WLRRAFOIAL", "WLRRAL", "WRBWFRBL", "WRESBAL"}
	windowedIDs = []string{"BAA10Y", "BAMLC0A0CM", "BAMLH0A0HYM2", "DEXJPUS", "DFF", "DGS2", "DTWEXBGS", "IORB", "RRPONTSYD", "SOFR", "SOFR99",
		"T10Y2Y", "T10Y3M", "T10YIE", "WALCL", "WDTGAL"}
)

func TestRunFetchWindowPerGroup(t *testing.T) {
	t.Parallel()
	day := contracts.Day("2026-11-06")
	src := &fakeSource{}
	j, err := New(src, &fakeWriter{}, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	ks, _, err := j.Plan(context.Background(), day)
	if err != nil {
		t.Fatal(err)
	}
	if len(ks) != 43 {
		t.Fatalf("keys = %d", len(ks))
	}
	j.Run(context.Background(), day, ks)
	if len(src.plans) != 3 {
		t.Fatalf("fetch calls = %d", len(src.plans))
	}
	for _, p := range src.plans {
		if p.To != day {
			t.Fatalf("To = %s", p.To)
		}
		from := contracts.Day("2026-11-06")
		if slices.Contains(p.SeriesIDs, "WALCL") {
			from = "2026-10-23"
		}
		if slices.Contains(p.SeriesIDs, "CPIAUCNS") {
			from = "2025-08-03"
		}
		if p.From != from {
			t.Fatalf("ids %v From = %s, want %s", p.SeriesIDs, p.From, from)
		}
	}
	ids := func(p sources.FetchPlan) []string { s := slices.Clone(p.SeriesIDs); slices.Sort(s); return s }
	got := [][]string{ids(src.plans[0]), ids(src.plans[1]), ids(src.plans[2])}
	if !slices.Equal(got[0], plainIDs) || !slices.Equal(got[1], windowedIDs) || !slices.Equal(got[2], longIDs) {
		t.Fatalf("groups = %v", got)
	}
}

func TestRunOnlyWindowedKeysMakeOneCall(t *testing.T) {
	t.Parallel()
	day := contracts.Day("2026-11-06")
	for name, c := range map[string]struct {
		ids  []string
		from contracts.Day
	}{
		"windowed": {windowedIDs, "2026-10-23"},
		"plain":    {plainIDs, day},
	} {
		src := &fakeSource{}
		j, err := New(src, &fakeWriter{}, fakeClock{})
		if err != nil {
			t.Fatal(err)
		}
		j.Run(context.Background(), day, keysOf(c.ids...))
		if len(src.plans) != 1 {
			t.Fatalf("%s: fetch calls = %d", name, len(src.plans))
		}
		if p := src.plans[0]; p.From != c.from || p.To != day || len(p.SeriesIDs) != len(c.ids) {
			t.Fatalf("%s: plan = %+v", name, p)
		}
	}
}

func TestRunWithoutUpsertIsRetryable(t *testing.T) {
	t.Parallel()
	w := &insertOnlyWriter{}
	src := &fakeSource{results: []fetchResult{{points: []contracts.SeriesPoint{val(4.1)}}}}
	j, err := New(src, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-11-05", keys)
	if res.Err == nil || res.Err.Kind() != contracts.Retryable {
		t.Fatalf("err = %v", res.Err)
	}
	if !strings.Contains(res.Err.Error(), "UpsertSeriesPoints") {
		t.Fatalf("error does not name the missing upsert: %v", res.Err)
	}
	if res.Usable != 0 || w.calls != 0 {
		t.Fatalf("usable %d, insert calls %d", res.Usable, w.calls)
	}
}

func TestRunUpsertsOnceWithWrittenBy(t *testing.T) {
	t.Parallel()
	w := &fakeWriter{}
	src := &fakeSource{results: []fetchResult{
		{points: []contracts.SeriesPoint{valOn(4.1, "2026-11-05")}},
		{points: []contracts.SeriesPoint{valOn(5.2, "2026-11-05")}},
	}}
	j, err := New(src, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-11-05", keysOf("DGS10", "WALCL"))
	if res.Err != nil || res.Returned != 2 || res.Usable != 2 {
		t.Fatalf("result = %+v", res)
	}
	if len(w.calls) != 1 || len(w.calls[0]) != 2 {
		t.Fatalf("calls = %v", w.calls)
	}
	if w.writtenBy[0] != "fred_series:2026-11-05" {
		t.Fatalf("writtenBy = %q", w.writtenBy[0])
	}
}

func TestRunEmptyFetchMakesNoUpsert(t *testing.T) {
	t.Parallel()
	w := &fakeWriter{}
	j, err := New(&fakeSource{}, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	res := j.Run(context.Background(), "2026-11-05", keys)
	if res.Err != nil || res.Returned != 0 || len(w.calls) != 0 {
		t.Fatalf("result = %+v, calls %v", res, w.calls)
	}
}

// monthlyFake answers a fetch with the stored points inside the asked range, like FRED.
type monthlyFake struct {
	plans  []sources.FetchPlan
	points []contracts.SeriesPoint
}

func (s *monthlyFake) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	s.plans = append(s.plans, p)
	var out []contracts.SeriesPoint
	for _, pt := range s.points {
		d := contracts.Day(pt.ObservationDate.Format("2006-01-02"))
		if slices.Contains(p.SeriesIDs, pt.SeriesID) && d >= p.From && d <= p.To {
			out = append(out, pt)
		}
	}
	return out, nil
}

// keyedWriter keeps rows by (series, date) like the by-key upsert and counts the rows new or changed per call.
type keyedWriter struct {
	rows    map[string]float64
	changed []int
}

func (w *keyedWriter) InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error {
	return errors.New("keyedWriter: insert must not be used")
}

func (w *keyedWriter) UpsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, _ string) (seriesdef.WriteCount, error) {
	n := 0
	for _, r := range rows {
		k := r.SeriesID + "@" + r.ObservationDate.Format("2006-01-02")
		if old, ok := w.rows[k]; !ok || old != *r.Value {
			w.rows[k] = *r.Value
			n++
		}
	}
	w.changed = append(w.changed, n)
	return seriesdef.WriteCount{Written: n}, nil
}

func TestLongSeriesLookback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	day := contracts.Day("2026-11-06")
	// 16 monthly points, 2025-08-04 .. 2026-11-04, and one older point before the 460 days.
	src := &monthlyFake{}
	for i := -1; i < 16; i++ {
		v := float64(300 + i)
		d := time.Date(2025, time.August, 4, 0, 0, 0, 0, time.UTC).AddDate(0, i, 0)
		src.points = append(src.points, contracts.SeriesPoint{SeriesID: "CPIAUCNS", ObservationDate: types.SerializableDate{Time: d}, Status: "present", Value: &v})
	}
	w := &keyedWriter{rows: map[string]float64{}}
	j, err := New(src, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	ks := keysOf("CPIAUCNS")
	res := j.Run(ctx, day, ks)
	if res.Err != nil || res.Returned != 16 || res.Usable != 16 {
		t.Fatalf("first run = %+v", res)
	}
	if len(src.plans) != 1 || src.plans[0].From != "2025-08-03" || src.plans[0].To != day {
		t.Fatalf("plans = %+v", src.plans)
	}
	if len(w.rows) != 16 || w.changed[0] != 16 {
		t.Fatalf("rows %d, changed %v", len(w.rows), w.changed)
	}
	res = j.Run(ctx, day, ks)
	if res.Err != nil || res.Returned != 16 || len(w.changed) != 2 || w.changed[1] != 0 || len(w.rows) != 16 {
		t.Fatalf("second run = %+v, changed %v, rows %d", res, w.changed, len(w.rows))
	}
}

// readerWriter is a fakeWriter that also reads points.
type readerWriter struct {
	fakeWriter
	readerFake
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func sizedRun(t *testing.T, day string, now time.Time, w interface {
	InsertSeriesPoints(context.Context, []contracts.SeriesPoint) error
}) *fakeSource {
	t.Helper()
	src := &fakeSource{}
	j, err := New(src, w, fixedClock{now})
	if err != nil {
		t.Fatal(err)
	}
	j.Run(context.Background(), contracts.Day(day), keysOf("WALCL", "CPIAUCNS"))
	return src
}

func storedTwoDaysBack() map[string][]contracts.SeriesPoint {
	return map[string][]contracts.SeriesPoint{"WALCL": {pt("WALCL", "2026-11-08", true)}, "CPIAUCNS": {pt("CPIAUCNS", "2026-11-08", true)}}
}

func TestRunPastDayFetchesFromTheGap(t *testing.T) {
	t.Parallel()
	w := &readerWriter{byID: storedTwoDaysBack()}
	src := sizedRun(t, "2026-11-10", time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC), w)
	if len(src.plans) != 2 {
		t.Fatalf("plans = %d", len(src.plans))
	}
	for _, p := range src.plans {
		if p.From != "2026-11-09" || p.To != "2026-11-10" {
			t.Fatalf("ids %v window %s..%s", p.SeriesIDs, p.From, p.To)
		}
	}
}

func TestRunTodayKeepsLookback(t *testing.T) {
	t.Parallel()
	w := &readerWriter{byID: storedTwoDaysBack()}
	src := sizedRun(t, "2026-11-10", time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC), w)
	want := map[string]contracts.Day{"WALCL": "2026-10-27", "CPIAUCNS": "2025-08-07"}
	for _, p := range src.plans {
		if p.From != want[p.SeriesIDs[0]] {
			t.Fatalf("ids %v From = %s", p.SeriesIDs, p.From)
		}
	}
	// a writer without the reader keeps the lookback for a past day too
	src = sizedRun(t, "2026-11-10", time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC), &fakeWriter{})
	for _, p := range src.plans {
		if p.From != want[p.SeriesIDs[0]] {
			t.Fatalf("no reader: ids %v From = %s", p.SeriesIDs, p.From)
		}
	}
}

func TestRunReaderErrorKeepsLookback(t *testing.T) {
	t.Parallel()
	w := &readerWriter{err: errors.New("db down")}
	src := sizedRun(t, "2026-11-10", time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC), w)
	want := map[string]contracts.Day{"WALCL": "2026-10-27", "CPIAUCNS": "2025-08-07"}
	if len(src.plans) != 2 {
		t.Fatalf("plans = %d", len(src.plans))
	}
	for _, p := range src.plans {
		if p.From != want[p.SeriesIDs[0]] {
			t.Fatalf("ids %v From = %s", p.SeriesIDs, p.From)
		}
	}
}

func TestRunDailyKeyNeedsTheRunDayPoint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		points []contracts.SeriesPoint
		usable int
	}{
		{"only an earlier point", []contracts.SeriesPoint{valOn(4.0, "2026-11-04")}, 0},
		{"only a later point", []contracts.SeriesPoint{valOn(4.0, "2026-11-06")}, 0},
		{"earlier and run day", []contracts.SeriesPoint{valOn(4.0, "2026-11-04"), valOn(4.1, "2026-11-05")}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := &fakeWriter{}
			j, err := New(&fakeSource{results: []fetchResult{{points: tc.points}}}, w, fakeClock{})
			if err != nil {
				t.Fatal(err)
			}
			res := j.Run(context.Background(), "2026-11-05", keys)
			if res.Err != nil || res.Usable != tc.usable || res.Returned != len(tc.points) {
				t.Fatalf("result = %+v", res)
			}
			if len(w.calls) != 1 || len(w.calls[0]) != len(tc.points) {
				t.Fatalf("points are written whatever their day: calls = %v", w.calls)
			}
		})
	}
}

// failingFor fails a fetch that asks for the series bad and answers any other with one valued point.
type failingFor struct{ bad string }

func (s failingFor) Fetch(_ context.Context, p sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	var out []contracts.SeriesPoint
	for _, id := range p.SeriesIDs {
		if id == s.bad {
			return nil, &kindErr{kind: contracts.Retryable}
		}
		out = append(out, contracts.SeriesPoint{SeriesID: id,
			ObservationDate: types.SerializableDate{Time: time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)}, Status: "present", Value: new(float64)})
	}
	return out, nil
}

// covers: A4
func TestOneSeriesFailureIsolated(t *testing.T) {
	t.Parallel()
	day := contracts.Day("2026-11-06")
	w := &keyedWriter{rows: map[string]float64{}}
	j, err := New(failingFor{bad: "WLFN"}, w, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	// The runner runs one key at a time: a failing series ends only its own key.
	for _, id := range []string{"WRBWFRBL", "WLFN", "WLRRAL"} {
		res := j.Run(context.Background(), day, keysOf(id))
		if (id == "WLFN") != (res.Err != nil) {
			t.Errorf("%s: err = %v", id, res.Err)
		}
	}
	for _, k := range []string{"WRBWFRBL@2026-11-04", "WLRRAL@2026-11-04"} {
		if _, ok := w.rows[k]; !ok {
			t.Errorf("%s not written: %v", k, w.rows)
		}
	}
	if _, ok := w.rows["WLFN@2026-11-04"]; ok {
		t.Errorf("WLFN written: %v", w.rows)
	}
}

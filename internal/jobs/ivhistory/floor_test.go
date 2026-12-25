package ivhistory

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// sampleBars are the bars of one subject in the captured rows of market.iv_ibkr (testdata/iv_floor_sample.txt:
// subject, day, state, rev, value); a row without a value is no bar.
func sampleBars(t *testing.T, subject string) []broker.Bar {
	t.Helper()
	raw, err := os.ReadFile("testdata/iv_floor_sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []broker.Bar
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		f := strings.Split(line, "\t")
		if f[0] == subject && f[4] != "NULL" {
			out = append(out, bar(f[1], f[4]))
		}
	}
	if len(out) == 0 {
		t.Fatalf("no sample rows of %s", subject)
	}
	return out
}

// sampleClock is 18:00 in Tokyo on the newest day of the sample, after the close there.
type sampleClock struct{}

func (sampleClock) Now() time.Time { return time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC) }

const sampleDay = contracts.Day("2026-12-25")

func contractEntry(market, secType, symbol, currency string) jobs.WatchEntry {
	return jobs.WatchEntry{Issuer: "cik:" + symbol, Market: market,
		Contract: broker.Contract{SecType: secType, Symbol: symbol, Currency: currency, ConID: 100}}
}

func buildEntry(t *testing.T, h broker.HistoryClient, st *memReadings, e jobs.WatchEntry) contracts.Job {
	t.Helper()
	j, err := New(h, st, st, []jobs.WatchEntry{e}, text, sampleClock{})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// runSym runs one key; an answer without a value is no failure of the run.
func runSym(t *testing.T, j contracts.Job, d contracts.Day, symbol string) {
	t.Helper()
	res := j.Run(context.Background(), d, keysOf(symbol))
	if res.Err != nil && res.Err.Kind() != contracts.NoValue {
		t.Fatal(res.Err)
	}
}

func TestJpFloorIvIsMissing(t *testing.T) {
	t.Parallel()
	// covers: A1
	for _, tc := range []struct {
		name, symbol string
		bars         []broker.Bar
		missing      map[string]bool // the days stored missing; every other bar is ok
	}{
		{"always the floor", "9501", sampleBars(t, "9501"), map[string]bool{
			"2026-12-16": true, "2026-12-17": true, "2026-12-18": true, "2026-12-21": true,
			"2026-12-22": true, "2026-12-23": true, "2026-12-24": true, "2026-12-25": true}},
		{"recovers from the floor", "6981", sampleBars(t, "6981"), map[string]bool{
			"2026-07-28": true, "2026-07-29": true, "2026-07-30": true, "2026-07-31": true,
			"2026-08-03": true, "2026-08-04": true, "2026-08-05": true, "2026-08-06": true}},
		{"a normal name", "8058", sampleBars(t, "8058"), map[string]bool{}},
		{"the edges of the tolerance", "7203", []broker.Bar{bar("2026-12-21", "0.190493"), bar("2026-12-22", "0.190495"),
			bar("2026-12-23", "0.1904929"), bar("2026-12-24", "0.1904951")},
			map[string]bool{"2026-12-21": true, "2026-12-22": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := &memReadings{}
			j := buildEntry(t, fixed(tc.bars...), st, contractEntry("JP", "STK", tc.symbol, "JPY"))
			runSym(t, j, sampleDay, tc.symbol)
			got := byDay(st)
			for _, b := range tc.bars {
				r := got[b.Day]
				if !tc.missing[b.Day] {
					if !isOk(r) || r.Value == nil {
						t.Errorf("%s %s = %+v, want ok", b.Day, b.Close, r)
					}
					continue
				}
				if string(r.State) != stateMissing || r.Value != nil || r.ReasonCode == nil || *r.ReasonCode != reasonBadIn {
					t.Errorf("%s %s = %+v, want missing bad_input", b.Day, b.Close, r)
				}
			}
		})
	}
}

func TestUsIvAtFloorStaysOk(t *testing.T) {
	t.Parallel()
	for _, e := range []jobs.WatchEntry{
		contractEntry("US", "STK", "AAPL", "USD"),
		contractEntry("US", "IND", "SPX", "USD"),
		contractEntry("JP", "IND", "N225", "JPY"),
	} {
		t.Run(e.Contract.Symbol, func(t *testing.T) {
			t.Parallel()
			st := &memReadings{}
			j := buildEntry(t, fixed(bar("2026-12-24", "0.190494")), st, e)
			runSym(t, j, "2026-12-24", e.Contract.Symbol)
			r := byDay(st)["2026-12-24"]
			if !isOk(r) || r.Value == nil || *r.Value != "0.190494" {
				t.Fatalf("reading %+v, want ok 0.190494", r)
			}
		})
	}
}

// A day already stored as no_input, whose bar then arrives at the floor, is answered: its reason becomes bad_input.
func TestJpFloorIvIsMissingOverNoInput(t *testing.T) {
	t.Parallel()
	// covers: A1
	noInput := reasonNoIn
	st := &memReadings{rows: []contracts.ReadingRecord{{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: "9501",
		Day: day("2026-12-24"), State: stateMissing, ReasonCode: &noInput, Rev: 1}}}
	j := buildEntry(t, fixed(bar("2026-12-24", "0.190494")), st, contractEntry("JP", "STK", "9501", "JPY"))
	runSym(t, j, "2026-12-24", "9501")
	r := byDay(st)["2026-12-24"]
	if r.ReasonCode == nil || *r.ReasonCode != reasonBadIn || r.Rev != 2 {
		t.Fatalf("reading %+v, want missing bad_input at rev 2", r)
	}
}

// A run of a placeholder day ends as answered without a value, also when the bad_input reading is stored already, so
// the runner marks the key and does not ask again before the window closes. The next run asks the daily days only.
func TestJpFloorDayIsAnswered(t *testing.T) {
	t.Parallel()
	// covers: A3
	st := &memReadings{}
	h := fixed(sampleBars(t, "9501")...)
	j := buildEntry(t, h, st, contractEntry("JP", "STK", "9501", "JPY"))
	for run := range 2 {
		res := j.Run(context.Background(), sampleDay, keysOf("9501"))
		if res.Err == nil || res.Err.Kind() != contracts.NoValue || res.Returned != 1 || res.Usable != 0 {
			t.Fatalf("run %d: result %+v, want a NoValue answer of one key", run, res)
		}
	}
	if len(h.queries) != 2 || h.queries[1].DurationDays != 5 {
		t.Fatalf("queries %+v, want the second run to ask the 5 daily days, not the 400 of an empty history", h.queries)
	}
}

// Only the placeholder of the day asked for answers it: a run whose bars hold it on an earlier day only is not ended
// without a value.
func TestJpFloorOnAnEarlierDayDoesNotAnswerTheDay(t *testing.T) {
	t.Parallel()
	st := &memReadings{}
	j := buildEntry(t, fixed(bar("2026-12-24", "0.190494")), st, contractEntry("JP", "STK", "9501", "JPY"))
	res := j.Run(context.Background(), sampleDay, keysOf("9501"))
	if res.Err != nil {
		t.Fatalf("result %+v, want no error", res)
	}
}

// The store's newer version of a day (the migration adds one) is where a later real value of the day goes.
func TestJpFloorDayRevisedGoesToNewestVersion(t *testing.T) {
	t.Parallel()
	bad := reasonBadIn
	st := &memReadings{rows: []contracts.ReadingRecord{{Name: "market.iv_ibkr", SubjectKind: "underlying", Subject: "9501",
		Day: day("2026-12-24"), Version: 2, State: stateMissing, ReasonCode: &bad, Rev: 2}}}
	j := buildEntry(t, fixed(bar("2026-12-24", "0.41")), st, contractEntry("JP", "STK", "9501", "JPY"))
	runSym(t, j, "2026-12-24", "9501")
	last := st.calls[len(st.calls)-1][0]
	if last.Version != 2 || last.Rev != 3 || !isOk(last) {
		t.Fatalf("written %+v, want ok at version 2 rev 3", last)
	}
}

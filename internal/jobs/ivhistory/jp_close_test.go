package ivhistory

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// runJpAt runs one Japanese name for 2026-12-11 with the clock at the Tokyo wall time at.
func runJpAt(t *testing.T, at string, st *memReadings, bars ...broker.Bar) (*fakeHistory, contracts.JobResult) {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	now, err := time.ParseInLocation("2006-01-02 15:04", at, loc)
	if err != nil {
		t.Fatal(err)
	}
	h := fixed(bars...)
	e := entry("7974")
	e.Market = "JP"
	e.Contract.Currency, e.Contract.Exchange = "JPY", "TSE"
	j, err := New(h, st, st, []jobs.WatchEntry{e}, text, nyClock{now})
	if err != nil {
		t.Fatal(err)
	}
	return h, j.Run(context.Background(), "2026-12-11", keysOf("7974"))
}

// covers: A2
func TestJpTodayNotStoredBeforeClose(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("7974", "2026-12-10", "0.20")}}
	_, res := runJpAt(t, "2026-12-11 14:00", st, bar("2026-12-11", "0.30"))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if r, ok := byDay(st)["2026-12-11"]; ok {
		t.Fatalf("a reading of today before the Tokyo close: %+v", r)
	}
}

func TestJpTodayStoredAfterClose(t *testing.T) {
	t.Parallel()
	st := &memReadings{rows: []contracts.ReadingRecord{storedOk("7974", "2026-12-10", "0.20")}}
	_, res := runJpAt(t, "2026-12-11 16:25", st, bar("2026-12-11", "0.30"))
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if r, ok := byDay(st)["2026-12-11"]; !ok || !isOk(r) {
		t.Fatalf("no ok reading of today after the close: %+v", byDay(st))
	}
}

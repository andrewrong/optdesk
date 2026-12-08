package main

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/local-e2e.md#3-local-check-net

const (
	netLookbackDays = 14 // the range both sides are read over, as the fred_series manifest's lookback
	netSeriesData   = "obs.series_point"
)

// netSeriesIDs are the FRED series of the fred_series manifest (internal/jobs/fredseries/job.toml, whose list is
// not exported); the macro page reads one of them. Own list, because the manifest gives no accessor.
var netSeriesIDs = []string{"DGS10", "DGS3MO", "SP500", "VIXCLS", "VXNCLS", "RVXCLS", "VXVCLS", "WALCL", "WDTGAL", "RRPONTSYD", "DFF", "BAMLH0A0HYM2"}

// checkFredNet is the FRED line of `ot check scheduler` (Decision 4g): with --net, the latest stored point of each
// FRED series against the latest public observation, FAIL when the stored day is older, EXPLAINED window_open
// while the window of the dataset is open (exps is what the scheduler check read). Without --net it prints one
// offline line and makes no network call. It only reads.
func checkFredNet(ctx context.Context, e *checkEnv, now time.Time, exps []store.Expectation) {
	zone := e.a.profile.Zone
	if zone == nil {
		zone = time.UTC
	}
	today := now.In(zone)
	if !e.opts.Net {
		e.c.emit(Result{Status: statusExplained, Check: "fred.public", Day: today.Format(schedDayLayout), Reason: "offline: pass --net"})
		return
	}
	fail := func(check, reason string) {
		e.c.emit(Result{Status: statusFail, Check: check, Reason: reason})
	}
	key := fredKey(e.a)
	if key == "" {
		fail("fred.public", "FRED_API_KEY is not set")
		return
	}
	dsn := e.a.getenv(pagesDSNName)
	if dsn == "" {
		fail("fred.stored", pagesDSNName+" is not set")
		return
	}
	ser, err := e.a.deps.openSeries(ctx, dsn)
	if err != nil {
		fail("fred.stored", causefDSN(err, dsn, "open series store with %s failed", pagesDSNName).Error())
		return
	}
	defer func() { _ = ser.Close() }()
	src, err := e.a.deps.newFRED(sources.FREDConfig{BaseURL: fredBaseURL, APIKey: key, Clock: e.a.deps.newClock()})
	if err != nil {
		fail("fred.public", "build FRED source failed")
		return
	}
	from := contracts.Day(today.AddDate(0, 0, -netLookbackDays).Format(schedDayLayout))
	to := contracts.Day(today.Format(schedDayLayout))
	pts, err := src.Fetch(ctx, sources.FetchPlan{SeriesIDs: netSeriesIDs, From: from, To: to})
	if err != nil {
		// The text of a source error carries no key; only the class is shown the same way as elsewhere.
		fail("fred.public", "fetch failed: "+err.Error())
		return
	}
	netCompare(ctx, e, ser, latestDays(pts), openFrom(now, exps), from, to)
}

// netCompare is one line per series: the stored latest day against the public one.
func netCompare(ctx context.Context, e *checkEnv, ser store.SeriesReader, public map[string]string, openFrom string, from, to contracts.Day) {
	for _, id := range netSeriesIDs {
		check := "fred." + id
		pub, ok := public[id]
		if !ok {
			e.c.emit(Result{Status: statusFail, Check: check, Reason: "no public observation in " + string(from) + ".." + string(to)})
			continue
		}
		stored, err := ser.SeriesPoints(ctx, id, from, to)
		if err != nil {
			e.c.emit(Result{Status: statusFail, Check: check, Day: pub, Reason: "read stored points failed"})
			continue
		}
		have := latestDays(stored)[id]
		switch {
		case have >= pub:
			e.c.emit(Result{Status: statusPass, Check: check, Day: pub, Reason: "stored " + have + " matches public"})
		case openFrom != "" && pub >= openFrom:
			e.c.emit(Result{Status: statusExplained, Check: check, Day: pub, Reason: "window_open"})
		default:
			e.c.emit(Result{Status: statusFail, Check: check, Day: pub, Reason: "stored " + dayOrNone(contracts.Day(have)) + " is older than public " + pub})
		}
	}
}

// latestDays is the latest observation day with a value, per series id.
func latestDays(pts []contracts.SeriesPoint) map[string]string {
	out := map[string]string{}
	for _, p := range pts {
		if p.Value == nil {
			continue
		}
		if d := p.ObservationDate.Format(schedDayLayout); d > out[p.SeriesID] {
			out[p.SeriesID] = d
		}
	}
	return out
}

// openFrom is the earliest ExpectedDay of a series window that is not complete and has not closed (DueBy after
// now), or "" when none is open. A stale series is explained only when its public day is on or after that day:
// the window of an older day has closed, so a stale value there is FAIL.
func openFrom(now time.Time, exps []store.Expectation) string {
	out := ""
	for _, x := range exps {
		if x.DatasetID != netSeriesData || x.Closed || x.PresentDay == x.ExpectedDay || !x.DueBy.After(now) {
			continue
		}
		if d := string(x.ExpectedDay); out == "" || d < out {
			out = d
		}
	}
	return out
}

package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/jobs/calendarhours"
	"github.com/andrewrong/optdesk/internal/jobs/calendarrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fredseries"
	"github.com/andrewrong/optdesk/internal/jobs/fundamentals"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/macroevents"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/statementcapture"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/flexsection"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// remainingRuleJobs builds the jobs of the ten packages with every instance (market and constructor variant), over
// stand-ins that are never called: only the rules of the jobs are read. The key is "<id>" or "<id> <constructor>".
func remainingRuleJobs(t *testing.T) map[string]contracts.Job {
	t.Helper()
	now := fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	out := map[string]contracts.Job{}
	add := func(name string, j contracts.Job, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = j
	}
	j, err := accountcapture.New(accountcapture.Config{Main: "main", Readers: map[string]broker.AccountReader{"main": struct{ broker.AccountReader }{}},
		Writer: struct{ store.AccountWriter }{}, Clock: now})
	add("account_capture", j, err)
	j, err = statementcapture.New(statementcapture.Config{Aliases: []string{"main"}, Sections: struct{ flexsection.Reader }{},
		Account: struct{ store.AccountWriter }{}, Marks: struct{ mark.Writer }{}, Calendar: struct{ clock.Calendar }{}, Clock: now})
	add("statement_capture", j, err)
	for _, mkt := range []string{"XNYS", "XTKS"} {
		j, err = calendarhours.New(mkt, struct{ broker.Broker }{}, struct{ clock.SessionSource }{}, struct{ clock.IBKRHours }{},
			struct{ hoursnotice.Store }{}, now, nil)
		add("calendar_hours "+mkt, j, err)
	}
	j, err = calendarrefresh.New(struct{ clock.SessionSource }{}, struct{ store.SessionDayStore }{}, struct{ clock.SessionDayDiffer }{}, now, nil)
	add("calendar_refresh", j, err)
	src, w := struct{ sources.Source }{}, struct{ store.SeriesWriter }{}
	j, err = fredseries.New(src, w, now)
	add("fred_series", j, err)
	j, err = fredseries.NewWithSecondary(src, src, w, now)
	add("fred_series secondary", j, err)
	j, err = fredseries.NewWithObservations(src, src, struct{ observation.Store }{}, w, now)
	add("fred_series observations", j, err)
	j, err = fundamentals.New(struct{ sources.FactSource }{}, struct{ store.FactWriter }{}, []jobs.WatchEntry{}, now)
	add("fundamentals", j, err)
	j, err = fxrefresh.New(struct{ broker.Broker }{}, struct{ broker.HistoryClient }{}, struct{ bar.FxRateWriter }{}, struct{ bar.FxRateReader }{}, now)
	add("fx_refresh", j, err)
	j, err = fxrefresh.NewIntraday(struct{ broker.Broker }{}, struct{ bar.FxRateIntradayUpserter }{}, now)
	add("fx_intraday", j, err)
	rel, err := macroevents.NewRelease("http://localhost", "k")
	if err != nil {
		t.Fatal(err)
	}
	j, err = macroevents.New(rel, struct{ macroevent.Writer }{}, now)
	add("macro_events", j, err)
	spots, err := spotrefresh.New(spotrefresh.Deps{Broker: struct{ broker.Broker }{}, Calendar: struct{ clock.Calendar }{},
		Resolver: struct{ store.InstrumentResolver }{}, Writer: struct{ spotrefresh.Writer }{}, Lister: struct{ spotrefresh.Lister }{}, Clock: now})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spots {
		out[s.ID()] = s
	}
	return out
}

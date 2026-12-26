package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// recentPoster is the fake poster that lists its open requests as queued, as the store does.
type recentPoster struct{ *fakePoster }

func (p recentPoster) Recent(context.Context, int) ([]jobrequest.Row, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []jobrequest.Row
	for i, r := range p.enqueued {
		out = append(out, jobrequest.Row{ID: int64(101 + i), Request: r, State: jobrequest.StateQueued})
	}
	return out, nil
}

func compItem(dataset, subject string, day contracts.Day, state workitem.State) workitem.Item {
	return workitem.Item{DatasetID: dataset, SubjectKey: subject, Day: day, State: state, Attempts: 1}
}

// retrySite is the site with the owner edit over a world of unfinished items at postNow (Friday morning in New York):
// two of the ledger and a missing dividend that can be retried; an earnings date that waits for its source, an option
// close whose window has passed, and one series confirmed without data.
func retrySite(t *testing.T) (http.Handler, *fakePoster) {
	t.Helper()
	a, _ := testApp(t, underlyingsEnv+"OT_PG_DSN_PAGES=postgres://pages\n")
	a.deps.newRuleParams = newDeps().newRuleParams
	missing := func(dataset string, day contracts.Day, key string) coverage.Cell {
		return coverage.Cell{Day: day, Dataset: dataset, Keys: 2, OK: 1, Missing: 1, MissingKeys: []string{key}}
	}
	cov := repairCoverage{[]coverage.Cell{
		missing("obs.dividend_expectation", "2026-11-06", "sym:MSFT"),
		missing("obs.earnings_date", "2026-11-06", "sym:AAPL"),
		missing("obs.option_eod", "2026-11-05", "WMT"),
	}}
	work := &compWork{items: []workitem.Item{
		compItem("obs.price_bar", "sym:WDC", "2026-11-04", workitem.StateGivenUp),
		compItem("obs.fx_rate", "USDJPY", "2026-11-05", workitem.StateRetry),
		compItem("obs.series_point", "T10YIE", "2026-11-03", workitem.StateConfirmedNone),
		compItem("obs.option_eod", "WMT", "2026-11-05", workitem.StateGivenUp),
	}}
	rd := compReaders(t, a, cov, work)
	a.deps.openRuns = nil
	rd.ext[siteOpsTodayKey] = runview.Reader(compRuns{rows: []runview.Row{{SessionDay: "2026-11-06",
		Dataset: "obs.earnings_date", Key: "sym:AAPL", Status: "done", ReasonCode: "upstream_missing",
		FinishedAt: postNow.Add(-time.Hour)}}})
	fp := newFakePoster()
	a.deps.ext[jobConsoleExtKey] = jobRequestOpeners{
		Poster: func(context.Context, string) (jobrequest.Poster, error) { return recentPoster{fp}, nil },
	}
	rd.edit = &ownerEdit{form: newDeps().newSettingsForm(nil, ownerTokenTTL, a.deps.newRuleParams()), token: postKey}
	return siteHandler(a, fakeClock{postNow}, "", rd, echoHandler, http.NotFoundHandler()), fp
}

func retryFields(job, subject, day string) url.Values {
	return url.Values{"action": {"retry"}, "job": {job}, "subject": {subject}, "day": {day}}
}

// requestText is a request as one line, to compare.
func requestText(r jobrequest.Request) string {
	force := ""
	if r.Force {
		force = " forced"
	}
	return r.JobID + " " + r.Day + " " + r.Scope + " " + strings.Join(r.Subjects, ",") + force
}

func requestTexts(fp *fakePoster) []string {
	out := []string{}
	for _, r := range fp.enqueued {
		out = append(out, requestText(r))
	}
	slices.Sort(out)
	return out
}

func TestRetryPostsOneNamedItem(t *testing.T) {
	t.Parallel()
	// covers: A4
	h, fp := retrySite(t)
	rec := jcPost(t, h, postKey, retryFields("bars_refresh", "sym:WDC", "2026-11-04"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got, want := requestTexts(fp), []string{"bars_refresh 2026-11-04 retry sym:WDC"}; !slices.Equal(got, want) {
		t.Fatalf("requests %q, want %q", got, want)
	}
	// the same item again is still one request; an item confirmed without data may be asked again.
	jcPost(t, h, postKey, retryFields("bars_refresh", "sym:WDC", "2026-11-04"))
	rec = jcPost(t, h, postKey, retryFields("fred_series", "T10YIE", "2026-11-03"))
	want := []string{"bars_refresh 2026-11-04 retry sym:WDC", "fred_series 2026-11-03 retry T10YIE"}
	if got := requestTexts(fp); rec.Code != http.StatusSeeOther || !slices.Equal(got, want) {
		t.Fatalf("%d, requests %q, want %q", rec.Code, got, want)
	}
}

func TestRetryRefusedWithReason(t *testing.T) {
	t.Parallel()
	// covers: A6
	h, fp := retrySite(t)
	for name, c := range map[string]struct {
		fields url.Values
		reason string
	}{
		"has a value":    {retryFields("bars_refresh", "sym:AAPL", "2026-11-05"), "已经有值"},
		"waits upstream": {retryFields("earnings_refresh", "sym:AAPL", "2026-11-06"), "在等上游数据"},
		"window passed":  {retryFields("option_eod", "WMT", "2026-11-05"), "期权窗口已过"},
	} {
		rec := jcPost(t, h, postKey, c.fields)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), c.reason) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if len(fp.enqueued) != 0 {
		t.Errorf("requests %q", requestTexts(fp))
	}
}

func TestRetryAllSkipsNotRetryable(t *testing.T) {
	t.Parallel()
	// covers: A5
	h, fp := retrySite(t)
	want := []string{
		"bars_refresh 2026-11-04 retry sym:WDC",
		"dividend_capture 2026-11-06 retry sym:MSFT",
		"fx_refresh 2026-11-05 retry USDJPY",
	}
	// a single retry first: the retry of all does not ask for it again, and a second press asks for nothing.
	jcPost(t, h, postKey, retryFields("fx_refresh", "USDJPY", "2026-11-05"))
	for press := range 2 {
		rec := jcPost(t, h, postKey, url.Values{"action": {"retry_all"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("press %d: %d %s", press, rec.Code, rec.Body)
		}
		if got := requestTexts(fp); !slices.Equal(got, want) {
			t.Fatalf("press %d: requests %q, want %q", press, got, want)
		}
	}
}

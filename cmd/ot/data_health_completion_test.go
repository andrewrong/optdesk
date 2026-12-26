package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// compWork is the work ledger as the page reads it; a non-nil err fails the read.
type compWork struct {
	items []workitem.Item
	err   error
}

func (w *compWork) Unfinished(context.Context, contracts.Day) ([]workitem.Item, error) {
	return w.items, w.err
}
func (w *compWork) Recorded(context.Context, contracts.Day) ([]workitem.Key, error) {
	out := []workitem.Key{}
	for _, it := range w.items {
		out = append(out, it.Key)
	}
	return out, w.err
}
func (*compWork) Close() error { return nil }

type compRuns struct{ rows []runview.Row }

func (r compRuns) RunsOn(_ context.Context, day contracts.Day) ([]runview.Row, error) {
	out := []runview.Row{}
	for _, x := range r.rows {
		if x.SessionDay == day {
			out = append(out, x)
		}
	}
	return out, nil
}
func (compRuns) ReasonsOn(context.Context, contracts.Day) ([]runview.Reason, error) {
	return nil, nil
}
func (compRuns) NotWired(context.Context) ([]runview.Reason, error) { return nil, nil }
func (compRuns) ReplaceReasons(context.Context, contracts.Day, string, string, []runview.Reason) error {
	return nil
}
func (compRuns) Close() error { return nil }

var _ ops.RunStore = compRuns{}

// compReaders opens the readers of the page through the openers of the site, as ot serve does.
func compReaders(t *testing.T, a *app, cov coverage.Reader, work *compWork) siteReaders {
	t.Helper()
	a.deps.ext = map[string]any{extDataHealth: dataHealthDeps{
		openCoverage: func(context.Context, string) (coverage.Reader, error) { return cov, nil },
		openWork:     func(context.Context, string) (workReader, error) { return work, nil },
	}}
	a.deps.openRuns = func(context.Context, string) (ops.RunStore, error) { return compRuns{}, nil }
	rd := siteReaders{ext: map[string]any{}}
	for key, open := range siteOpeners {
		if key != siteDataHealthKey && key != siteDataHealthWorkKey && key != siteOpsTodayKey {
			continue
		}
		v, ok := open(t.Context(), a, func(io.Closer, error) bool { return true })
		if !ok {
			t.Fatalf("opener %s", key)
		}
		if v != nil {
			rd.ext[key] = v
		}
	}
	return rd
}

func completionJSON(t *testing.T, body []byte) *data_health_page.CompletionVM {
	t.Helper()
	var doc struct {
		Completion *data_health_page.CompletionVM `json:"completion"`
		Datasets   []data_health_page.Dataset     `json:"datasets"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Datasets) == 0 {
		t.Fatalf("the page lost its datasets: %s", body)
	}
	return doc.Completion
}

func TestDataHealthSiteCarriesCompletion(t *testing.T) {
	t.Parallel()
	// covers: A7
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	cov := fakeCoverage{cells: []coverage.Cell{{Day: "2026-11-13", Dataset: "obs.fx_rate", Keys: 2, OK: 2}}}
	work := &compWork{items: []workitem.Item{{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY", Day: "2026-11-13",
		State: workitem.StateRetry, Attempts: 1, NextTryAt: dataHealthDay().Add(time.Hour)}}}
	rd := compReaders(t, a, cov, work)

	code, body := dataHealthGet(t, a, rd)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	validateDataHealth(t, body)
	got := completionJSON(t, body)
	if got == nil || got.Total != len(jobTable) || got.Done != len(jobTable)-1 || len(got.Categories) != 6 ||
		got.Categories[0].Key != "prices" || len(got.Categories[0].Open) != 1 {
		t.Fatalf("completion %+v", got)
	}

	// a ledger that cannot be read leaves the block out and the page as it was.
	work.err = errors.New("ledger down")
	code, body = dataHealthGet(t, a, rd)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	validateDataHealth(t, body)
	if got := completionJSON(t, body); got != nil {
		t.Fatalf("completion without a ledger: %+v", got)
	}
}

func TestDataHealthLevelRoute(t *testing.T) {
	t.Parallel()
	// covers: A7
	a, _ := testApp(t, "OT_PG_DSN_PAGES=postgres://pages\n")
	cov := fakeCoverage{cells: []coverage.Cell{{Day: "2026-11-13", Dataset: "obs.fx_rate", Keys: 2, OK: 2}}}
	work := &compWork{}
	rd := compReaders(t, a, cov, work)
	clk := clockwork.NewFakeClockAt(dataHealthDay())
	h := siteHandler(a, clk, "", rd, echoHandler, http.NotFoundHandler())
	level := func() string {
		t.Helper()
		rec := settingsGet(t, h, http.MethodGet, "/data-health/level")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if got := level(); got != `{"level":"ok"}` {
		t.Fatalf("level %q", got)
	}
	work.items = []workitem.Item{{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY", Day: "2026-11-13",
		State: workitem.StateGivenUp}}
	// the answer is kept for 60 seconds.
	clk.Advance(59 * time.Second)
	if got := level(); got != `{"level":"ok"}` {
		t.Fatalf("level within a minute %q", got)
	}
	clk.Advance(2 * time.Second)
	if got := level(); got != `{"level":"down"}` {
		t.Fatalf("level after a minute %q", got)
	}
}

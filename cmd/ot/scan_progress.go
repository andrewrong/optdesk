package main

import (
	"context"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

// Design: R-optdesk-202. The scan progress of a market: the planned contracts are the items of the open plan of the
// market's slot for its session day; the captured ones are those with a stored open row of that day; the scan runs
// while a row of ops.capture_run of the market's pull dataset (obs.option_open for US, obs.option_open.jp for JP, the
// PullDatasetID and PullDatasetIDJP the pull writes) has the status running.

// runningStatus is the status of a capture run that has not finished.
const runningStatus = "running"

// openRowOK is the status of an obs.option_open row with a usable quote (the status the open capture treats as ok).
const openRowOK = 1

// scanProgressReader is the reader the candidates page gets. A missing plan or open reader gives no reader; a missing
// run reader means no market is running; a market whose reads fail is left out.
func scanProgressReader(plan openquote.OptionOpenPlanStore, open openquote.OptionOpenReader, runs runview.Reader,
	now time.Time) func(context.Context) []option_candidates_page.ScanProgressRead {
	if plan == nil || open == nil {
		return nil
	}
	return func(ctx context.Context) []option_candidates_page.ScanProgressRead {
		markets, err := liveMarkets()
		if err != nil {
			return nil
		}
		var out []option_candidates_page.ScanProgressRead
		for _, m := range markets {
			if r, ok := marketScan(ctx, plan, open, runs, m, now); ok {
				out = append(out, r)
			}
		}
		return out
	}
}

func marketScan(ctx context.Context, plan openquote.OptionOpenPlanStore, open openquote.OptionOpenReader, runs runview.Reader,
	m liveMarket, now time.Time) (option_candidates_page.ScanProgressRead, bool) {
	day := m.dayOf(now)
	r := option_candidates_page.ScanProgressRead{Market: strings.ToLower(m.name)}
	items, err := plan.Plan(ctx, day, m.slot)
	if err != nil {
		return r, false
	}
	planned := map[int]bool{}
	for _, it := range items {
		planned[it.InstrumentID] = true
	}
	r.Planned = len(planned)
	if r.Planned == 0 {
		return r, true
	}
	rows, err := open.OptionOpen(ctx, day)
	if err != nil {
		return r, false
	}
	stored, usable := map[int]bool{}, map[int]bool{}
	for _, row := range rows {
		if !planned[row.InstrumentID] {
			continue
		}
		stored[row.InstrumentID] = true
		if r.First.IsZero() || row.ReceivedAt.Before(r.First) {
			r.First = row.ReceivedAt
		}
		if row.ReceivedAt.After(r.Last) {
			r.Last = row.ReceivedAt
		}
		if row.Status == openRowOK {
			usable[row.InstrumentID] = true
		}
	}
	r.Captured, r.Usable = len(stored), len(usable)
	r.Running = marketRunning(ctx, runs, day, pullDatasetOf(m))
	return r, true
}

// pullDatasetOf is the dataset id of the pull of a market.
func pullDatasetOf(m liveMarket) string {
	if strings.EqualFold(m.name, "JP") {
		return optionopen.PullDatasetIDJP
	}
	return optionopen.PullDatasetID
}

// marketRunning reports whether a run of the dataset is running on day; a missing or failing reader says no.
func marketRunning(ctx context.Context, runs runview.Reader, day contracts.Day, dataset string) bool {
	if runs == nil {
		return false
	}
	rows, err := runs.RunsOn(ctx, day)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if row.Dataset == dataset && row.Status == runningStatus {
			return true
		}
	}
	return false
}

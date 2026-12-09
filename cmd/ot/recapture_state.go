package main

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-185. The candidates page shows, per underlying and per market, the newest re-capture request of
// today: queued or running with its keys, or how it ended. The keys of one underlying are one; the keys of a market are
// the stock names of its watch list. The queue keeps no count of finished keys while a request runs, so a running
// request shows none done; a finished one shows all.

// recentRequests is how many of the newest requests are read for the states.
const recentRequests = 200

// recaptureStates is the reader the candidates page gets: the newest request of every (market, scope) of today in the
// market zone. marketKeys gives the keys of a whole-market request. A reader that fails gives no states.
func recaptureStates(rd jobrequest.Reader, now time.Time, marketKeys func(market string) int) func(context.Context) []option_candidates_page.RecaptureState {
	if rd == nil {
		return nil
	}
	return func(ctx context.Context) []option_candidates_page.RecaptureState {
		rows, err := rd.Recent(ctx, recentRequests)
		if err != nil {
			return nil
		}
		type key struct{ job, scope string }
		seen := map[key]bool{}
		var out []option_candidates_page.RecaptureState
		for _, row := range rows {
			m, ok := recaptureMarketOf(row.Request.JobID)
			loc, lerr := time.LoadLocation(m.zone)
			k := key{row.Request.JobID, row.Request.Scope}
			if !ok || lerr != nil || seen[k] || row.Request.Day != now.In(loc).Format(time.DateOnly) {
				continue
			}
			seen[k] = true
			out = append(out, recaptureStateOf(row, m, marketKeys))
		}
		return out
	}
}

func recaptureStateOf(row jobrequest.Row, m recaptureMarket, marketKeys func(string) int) option_candidates_page.RecaptureState {
	market := map[string]string{"option_recapture": "us", "option_recapture_jp": "jp"}[m.jobID]
	total := 1
	if row.Request.Scope == "" {
		total = marketKeys(market)
	}
	s := option_candidates_page.RecaptureState{Market: market, Symbol: row.Request.Scope, State: string(row.State), KeysTotal: total}
	switch row.State {
	case jobrequest.StateDone:
		s.KeysDone = total
	case jobrequest.StateRefused, jobrequest.StateFailed, jobrequest.StateInterrupted:
		s.ReasonCode = row.Reason
		if s.ReasonCode == "" {
			s.ReasonCode = "unknown"
		}
	case jobrequest.StateQueued, jobrequest.StateRunning, jobrequest.StateWithdrawn:
	}
	return s
}

// watchMarketKeys counts the stock names of the watch list of a market ("us" or "jp"); zero when the list cannot be read.
func watchMarketKeys(a *app) func(string) int {
	return func(market string) int {
		entries, err := loadWatch(a)
		if err != nil {
			return 0
		}
		want := map[string]string{"us": "US", "jp": "JP"}[market]
		n := 0
		for _, e := range entries {
			if e.Market == want && e.Issuer != "" && e.Contract.SecType == instrumentclass.SecTypeStock {
				n++
			}
		}
		return n
	}
}

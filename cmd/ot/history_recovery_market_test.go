package main

import (
	"testing"
	"time"

	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Design: R-optdesk-363. The history recovery also asks the market instances of the history jobs (bars_refresh_jp,
// iv_history_jp), and a day on which every key was tried and failed is a gap to ask again.

// jpRecoveryRig is a pass at 10:00 UTC on Thursday 2026-11-05: Tokyo has closed, New York has not opened. The
// contracts are the Tokyo subject 7203 of each dataset.
func jpRecoveryRig(t *testing.T, cs ...completeness.Contract) *cgRig {
	t.Helper()
	now := time.Date(2026, time.November, 5, 10, 0, 0, 0, time.UTC)
	r := newCGRig(t, now, cs...)
	p := *r.host.contractPassOf()
	p.calendars = make([]string, len(cs))
	for i := range cs {
		p.calendars[i] = "XTKS"
	}
	p.sessions = jobshared.UnionCalendar(cgMarketSessions{})
	r.host.setContractPass(p)
	return r
}

func ivContract(start string, subjects ...string) completeness.Contract {
	c := barsContract(start, subjects...)
	c.Dataset = "readings.reading"
	return c
}

func TestHistoryRecoveryIncludesMarketInstances(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := jpRecoveryRig(t, barsContract("2026-11-02", "7203"))
	r.valid(t, "obs.price_bar", "7203", cgDays("2026-11-02", "2026-11-04")...)

	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantCGRequests(t, "history back", r.post.requests(), req("bars_refresh_jp", "2026-11-05"))
}

func TestHistoryRecoveryRequestsFailedToday(t *testing.T) {
	t.Parallel()
	// covers: A2
	r := jpRecoveryRig(t, ivContract("2026-11-02", "7203", "6758"))
	for _, s := range []string{"7203", "6758"} {
		r.valid(t, "readings.reading", s, cgDays("2026-11-02", "2026-11-04")...)
		r.write(t, "readings.reading", s, "ibkr", completeness.StatusMissing, "2026-11-05")
	}

	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantCGRequests(t, "history back", r.post.requests(), req("iv_history_jp", "2026-11-05"))
}

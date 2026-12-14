package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// Design: R-optdesk-238. A history farm that comes back does not request again a (job, day) whose last request is done
// and whose gap keys are the ones that request already ran: the gateway quota is spent on real changes only.

// unchangedRig has MSFT without a bar on 11-04, and AAPL too when aaplGap. The pass has requested bars_refresh for the
// day and the request is done, having run MSFT only (AAPL was already present then).
func unchangedRig(t *testing.T, aaplGap bool) *cgRig {
	t.Helper()
	r := newCGRig(t, ny(6, 17, 0), barsContract("2026-11-02", "AAPL", "MSFT"))
	aapl := cgDays("2026-11-02", "2026-11-06")
	if aaplGap {
		aapl = []string{"2026-11-02", "2026-11-03", "2026-11-05", "2026-11-06"}
	}
	r.valid(t, "obs.price_bar", "AAPL", aapl...)
	r.valid(t, "obs.price_bar", "MSFT", "2026-11-02", "2026-11-03", "2026-11-05", "2026-11-06")
	if aaplGap {
		r.valid(t, "obs.price_bar", "AAPL", "2026-11-04") // the request is made while AAPL still has its bar
	}
	wantCGRequests(t, "catch-up", r.pass(t), req("bars_refresh", "2026-11-04"))
	lines := []jobrequest.KeyLine{
		{Dataset: "obs.price_bar", Subject: "AAPL", Group: "already_present", Mark: "present"},
		{Dataset: "obs.price_bar", Subject: "MSFT", Group: "ran", Status: "done", Attempt: 1},
	}
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, lines)
	if aaplGap {
		r.write(t, "obs.price_bar", "AAPL", "ibkr", "missing", "2026-11-04") // then AAPL's bar of the day is lost
	}
	return r
}

func TestHistoryRecoverySkipsUnchangedGap(t *testing.T) {
	t.Parallel()
	// covers: A3
	t.Run("same gap keys inside the backoff", func(t *testing.T) {
		t.Parallel()
		r := unchangedRig(t, false)
		r.clk.Advance(time.Minute)
		if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		wantCGRequests(t, "history back", r.post.requests()[1:])
	})
	t.Run("a new gap key is requested", func(t *testing.T) {
		t.Parallel()
		r := unchangedRig(t, true)
		r.clk.Advance(time.Minute)
		if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		wantCGRequests(t, "history back", r.post.requests()[1:], req("bars_refresh", "2026-11-04"))
	})
	t.Run("the real gap is retried after the backoff", func(t *testing.T) {
		t.Parallel()
		r := unchangedRig(t, false)
		r.clk.Advance(catchUpBackoffFirst)
		if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		wantCGRequests(t, "history back", r.post.requests()[1:], req("bars_refresh", "2026-11-04"))
	})
}

// The ordinary catch-up asks again for the same gap keys only after the wait that follows the last request.
func TestCatchupSkipsUnchangedGap(t *testing.T) {
	t.Parallel()
	r := unchangedRig(t, false)
	r.clk.Advance(time.Minute)
	wantCGRequests(t, "inside the backoff", r.pass(t))
	r.clk.Advance(catchUpBackoffFirst)
	wantCGRequests(t, "after the backoff", r.pass(t), req("bars_refresh", "2026-11-04"))
}

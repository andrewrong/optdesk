package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// A fault (a failure that is no confirmed data fact) is retried by catch-up at the slow permanent interval: not
// hot, and not never.
func TestNonFactErrorIsRetriableFaultByCatchUp(t *testing.T) {
	// covers: A2
	t.Parallel()
	r := backoffRig(t)
	want := req("bars_refresh", "2026-11-04")
	wantCGRequests(t, "first pass", r.pass(t), want)
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, []jobrequest.KeyLine{{Dataset: "obs.price_bar", Subject: "MSFT",
		Group: "ran", Status: "done", ErrorCode: "fault"}})
	for _, w := range []time.Duration{30 * time.Minute, 6 * time.Hour, 24 * time.Hour, 72*time.Hour - time.Minute} {
		r.clk.Advance(w - (r.clk.Now().Sub(ny(6, 7, 0))))
		wantCGRequests(t, "fault, "+w.String()+" later", r.pass(t))
	}
	r.clk.Advance(time.Minute)
	wantCGRequests(t, "fault, 72h later", r.pass(t), want)
}

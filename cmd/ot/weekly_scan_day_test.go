package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// The weekly scan waits for its weekday, Sunday by default (R-optdesk-98).

func TestWeeklyScanDefaultsToSunday(t *testing.T) {
	t.Parallel()
	// covers: A1
	led := &memScanLedger{}
	wednesday := ny(4, 10, 0)
	r, _ := scanRig(t, wednesday, scanOpts{led: led}, map[string][]string{"obs.price_bar": {"2026-11-05"}})
	wantCGRequests(t, "wednesday, no last scan", scan(t, r))
	if _, sets := led.state(); sets != 0 {
		t.Fatalf("ledger written %d times on a day that is not the scan day", sets)
	}
	r.clk.Advance(2*24*time.Hour + 23*time.Hour) // Saturday evening
	wantCGRequests(t, "saturday", scan(t, r))
	r.clk.Advance(15 * time.Hour) // Sunday morning
	wantCGRequests(t, "sunday", scan(t, r), req("bars_refresh", "2026-11-05"))
	r.post.finishOpen(jobrequest.StateDone, reasonCompleted, nil)
	r.clk.Advance(catchUpEvery)
	wantCGRequests(t, "sunday, second pass", scan(t, r))
}

func TestScanAndCatchupShareCap(t *testing.T) {
	t.Parallel()
	// covers: A2
	days := cgDays("2026-10-05", "2026-11-06") // 25 session days each: 50 missing in all
	r, _ := scanRig(t, scanDay, scanOpts{led: &memScanLedger{}}, map[string][]string{"obs.price_bar": days, "obs.fx_rate": days})
	r.host.catchUpPass(t.Context())
	if got := len(r.post.requests()); got != catchUpCap {
		t.Fatalf("one pass dispatched %d requests, want %d (catch-up and scan share the cap)", got, catchUpCap)
	}
}

func TestReconnectTriggersCatchupViaWiring(t *testing.T) {
	t.Parallel()
	// covers: A4
	r, fh, p := reconnectRig(t, ny(6, 17, 0))
	p.(*gatewayPass).onReconnect = nil // as newGatewayPass builds it: the production wiring sets the hook
	wireReconnect(p, r.host)
	passAt(t, p, fh, "down")
	passAt(t, p, fh, "up")
	wantCGRequests(t, "after the reconnect", r.post.requests(), req("account_capture", "2026-11-06"))
	passAt(t, p, fh, "up")
	wantCGRequests(t, "gateway stays up", r.post.requests(), req("account_capture", "2026-11-06"))
}

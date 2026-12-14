package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/jobs"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
)

// Design: R-optdesk-238. The bars of a watch entry are stored under the name of its instrument (AAPL) while the contract
// names the key by its issuer (cik:0000320193). A day whose every key has its bar is complete, and is not requested.

const aaplIssuer = "cik:0000320193"

// issuerRig is a bars contract of one issuer key whose bars are stored by instrument name on the given days.
func issuerRig(t *testing.T, days ...string) *cgRig {
	t.Helper()
	r := newCGRig(t, postNow, barsContract("2026-11-02", aaplIssuer))
	r.valid(t, "obs.price_bar", "AAPL", days...)
	watch := []jobs.WatchEntry{{Issuer: aaplIssuer, Market: "US", Contract: broker.Contract{Symbol: "AAPL", SecType: "STK", Currency: "USD"}}}
	r.host.setContractPass(contractPass{contracts: r.cs, calendars: cgCalendars(r.cs), obs: withIssuerAliases(r.st, watch), gaps: r.led,
		sessions: jobshared.UnionCalendar(cgSessions{}), permanentEvery: 72 * time.Hour})
	return r
}

func TestCatchupSkipsCompleteDay(t *testing.T) {
	t.Parallel()
	// covers: A4
	t.Run("every day has its bar", func(t *testing.T) {
		t.Parallel()
		r := issuerRig(t, cgDays("2026-11-02", "2026-11-05")...)
		wantCGRequests(t, "pass", r.pass(t))
	})
	t.Run("a day without its bar is still requested", func(t *testing.T) {
		t.Parallel()
		r := issuerRig(t, "2026-11-02", "2026-11-03", "2026-11-05")
		wantCGRequests(t, "pass", r.pass(t), req("bars_refresh", "2026-11-04"))
	})
}

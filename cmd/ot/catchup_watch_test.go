package main

import (
	"context"
	"testing"

	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

func TestWatchNamesInBarsContract(t *testing.T) {
	t.Parallel()
	// covers: A2
	ctx := context.Background()
	watch := []jobs.WatchEntry{{Issuer: "cik:0000320193", Market: "US"}}
	watch[0].Contract.Symbol, watch[0].Contract.Currency, watch[0].Contract.SecType = "AAPL", "USD", "STK"
	cs, err := catchUpContracts(ctx, quietLog(), jobshared.UnionCalendar(cgSessions{}), watch)
	if err != nil {
		t.Fatal(err)
	}
	g := gapReaderOf(observationmem.NewMemory(nil), cs)
	states, err := g.KeyStates(ctx, "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	key := contracts.ExpectedKey{DatasetID: "obs.price_bar", SubjectKey: "cik:0000320193"}
	if states[key] != reconcile.KeyOpen {
		t.Fatalf("watch key state %q, want %q (states %v)", states[key], reconcile.KeyOpen, states)
	}
}

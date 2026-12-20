package main

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: R-optdesk-353. The history recovery asks iv_history only for a day with an open key iv_history plans.

func TestHistoryRecoverySkipsDayNotOwned(t *testing.T) {
	t.Parallel()
	// covers: A1
	iv, other := cuKey("iv:AAPL"), cuKey("other:AAPL")
	led := newOpsMem("")
	markAll(t, led, store.StatusPresent, iv)
	r := cuOwnerRig(t, led, []contracts.ExpectedKey{iv, other},
		cuJob{id: "iv_history", keys: []contracts.ExpectedKey{iv}},
		cuJob{id: "other_job", keys: []contracts.ExpectedKey{other}})
	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.enqueuedOf("iv_history"); len(got) != 0 {
		t.Fatalf("iv_history enqueued %v, want none", got)
	}
}

func TestHistoryRecoveryRequestsOwnedOpenDay(t *testing.T) {
	t.Parallel()
	// covers: A2
	iv := cuKey("iv:AAPL")
	r := cuOwnerRig(t, newOpsMem(""), []contracts.ExpectedKey{iv}, cuJob{id: "iv_history", keys: []contracts.ExpectedKey{iv}})
	if _, err := r.host.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := len(r.enqueuedOf("iv_history"))
	if before == 0 {
		t.Fatal("catch-up enqueued nothing for iv_history")
	}
	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := r.enqueuedOf("iv_history")
	if len(got) <= before || !slices.Contains(got[before:], "2026-11-05") {
		t.Fatalf("iv_history enqueued %v after %d, want the taken day again", got, before)
	}
}

func TestHistoryRecoveryQueuesWhenOwnershipUnknown(t *testing.T) {
	t.Parallel()
	// covers: A3
	iv := cuKey("iv:AAPL")
	r := cuOwnerRig(t, failingLedger{newOpsMem("")}, []contracts.ExpectedKey{iv}, cuJob{id: "iv_history", keys: []contracts.ExpectedKey{iv}})
	if err := r.host.recoverHistoryGaps(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.enqueuedOf("iv_history"); !slices.Contains(got, "2026-11-05") {
		t.Fatalf("iv_history enqueued %v, want 2026-11-05 among them", got)
	}
}

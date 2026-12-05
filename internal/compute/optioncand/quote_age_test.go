package optioncand

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
)

var runAt = time.Date(2026, 11, 9, 14, 40, 0, 0, time.UTC)

// covers: A3
func TestQuoteGateRejectsStaleAndFrozen(t *testing.T) {
	t.Parallel()
	p := testParams()
	p.MaxQuoteAgeMinutes = 30
	cases := []struct {
		name       string
		age        time.Duration // run time minus received_at; 0 means an eod row with no received_at
		mdt        int
		wantStatus compute.GateStatus
		wantReason string
	}{
		{"fresh live", 29 * time.Minute, 1, compute.GatePass, ""},
		{"exactly at the limit", 30 * time.Minute, 1, compute.GatePass, ""},
		{"one minute over", 31 * time.Minute, 1, compute.GateBlock, "stale_quote"},
		{"frozen and fresh", time.Minute, 2, compute.GateBlock, "frozen_quote"},
		{"frozen eod row", 0, 2, compute.GateBlock, "frozen_quote"},
		{"old eod row has no age", 0, 1, compute.GatePass, ""},
		{"delayed stays unknown", time.Minute, 3, compute.GateUnknown, "delayed_data"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := baseInput()
			in.RunAt = runAt
			in.Quotes[0].MarketDataType = tc.mdt
			if tc.age > 0 {
				in.Quotes[0].ReceivedAt = runAt.Add(-tc.age)
			}
			put := only(t, New().Evaluate(in, p))
			wantGate(t, put, "quote", tc.wantStatus, tc.wantReason)

			cin := callInput()
			cin.RunAt = runAt
			cin.Quotes[0].MarketDataType = tc.mdt
			if tc.age > 0 {
				cin.Quotes[0].ReceivedAt = runAt.Add(-tc.age)
			}
			call := only(t, New().Evaluate(cin, p))
			wantGate(t, call, "quote", tc.wantStatus, tc.wantReason)
		})
	}
}

package optioncand

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A1
// A capture lands in batches over ~24 minutes (real log: batch-001 22:37 to batch-028 23:01, run 23:10). The age
// counts from the end of the capture, so the first batch is not stale although it was received 33 minutes before.
func TestStaleMeasuredFromCaptureEnd(t *testing.T) {
	t.Parallel()
	p := testParams()
	p.MaxQuoteAgeMinutes = 30
	end := time.Date(2026, 11, 9, 14, 30, 0, 0, time.UTC)
	cases := []struct {
		name       string
		received   time.Duration // before the end of the capture
		sinceEnd   time.Duration // run time minus the end of the capture
		notLatest  bool
		wantStatus compute.GateStatus
		wantReason string
	}{
		{"first batch, run 10 minutes after the end", 24 * time.Minute, 10 * time.Minute, false, compute.GatePass, ""},
		{"last batch", 0, 10 * time.Minute, false, compute.GatePass, ""},
		{"capture end older than the limit", 0, 31 * time.Minute, false, compute.GateBlock, "stale_quote"},
		{"older capture", 0, 40 * time.Minute, true, compute.GateBlock, "stale_quote"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := baseInput()
			in.RunAt = end.Add(tc.sinceEnd)
			in.Quotes[0].ReceivedAt = end.Add(-tc.received)
			in.Quotes[0].CaptureEndAt = end
			in.Quotes[0].NotLatestCapture = tc.notLatest
			put := only(t, New().Evaluate(in, p))
			wantGate(t, put, "quote", tc.wantStatus, tc.wantReason)
		})
	}
}

package quotesnapshot

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A1
func TestQuoteSnapshotFutureSlotNotCollected(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, now string }{
		{"minute before", "2026-11-05 09:44"},
		{"midnight backfill", "2026-11-05 00:10"},
		{"day before", "2026-11-04 15:30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, w, r := &fakeBroker{}, &fakeWriter{}, &fakeResolver{}
			j := newJob(t, "", b, r, w, tc.now)
			res := j.Run(context.Background(), testDay, []contracts.ExpectedKey{slotKey("0945")})
			if res.Err != nil || res.Returned != 0 || res.Usable != 0 {
				t.Fatalf("res = %+v", res)
			}
			if len(b.calls) != 0 || len(w.calls) != 0 {
				t.Fatalf("broker calls %d, writes %d", len(b.calls), len(w.calls))
			}
		})
	}
}

package quotesnapshot

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A2
func TestQuoteSnapshotPassedSlotNoValue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, now string
		day       contracts.Day
	}{
		{"after grace", "2026-11-05 09:56", testDay},
		{"later in the day", "2026-11-05 15:00", testDay},
		{"earlier date", "2026-11-06 09:50", testDay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, w, r := &fakeBroker{}, &fakeWriter{}, &fakeResolver{}
			j := newJob(t, "", b, r, w, tc.now)
			res := j.Run(context.Background(), tc.day, []contracts.ExpectedKey{slotKey("0945")})
			if res.Err == nil || res.Err.Kind() != contracts.NoValue {
				t.Fatalf("err = %v, want no_value", res.Err)
			}
			if len(b.calls) != 0 || len(w.calls) != 0 {
				t.Fatalf("broker calls %d, writes %d", len(b.calls), len(w.calls))
			}
		})
	}
}

// covers: A2
func TestQuoteSnapshotPassedSlotNoValueKeepsOtherKeys(t *testing.T) {
	t.Parallel()
	b, w, r := &fakeBroker{}, &fakeWriter{}, &fakeResolver{}
	j := newJob(t, "", b, r, w, "2026-11-05 12:32")
	res := j.Run(context.Background(), testDay, []contracts.ExpectedKey{slotKey("0945"), slotKey("1230")})
	if res.Err != nil || res.Returned != 3 {
		t.Fatalf("res = %+v", res)
	}
	if len(w.calls) != 1 || w.calls[0][0].Slot != "1230" {
		t.Fatalf("writes = %v", w.calls)
	}
}

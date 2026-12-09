package quotesnapshot

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A3
func TestQuoteSnapshotCollectsOnlyDueSlot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, now, slot string }{
		{"at the slot", "2026-11-05 12:30", "1230"},
		{"inside grace", "2026-11-05 12:40", "1230"},
		{"first slot", "2026-11-05 09:45", "0945"},
		{"last slot", "2026-11-05 15:35", "1530"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b, w, r := &fakeBroker{}, &fakeWriter{}, &fakeResolver{}
			j := newJob(t, "", b, r, w, tc.now)
			keys := []contracts.ExpectedKey{slotKey("0945"), slotKey("1230"), slotKey("1530")}
			res := j.Run(context.Background(), testDay, keys)
			if res.Err != nil && res.Err.Kind() != contracts.NoValue {
				t.Fatalf("err = %v", res.Err)
			}
			if len(w.calls) != 1 || len(w.calls[0]) != 3 {
				t.Fatalf("writes = %v", w.calls)
			}
			for _, row := range w.calls[0] {
				if row.Slot != tc.slot || row.SessionDay.Format("2006-01-02") != string(testDay) {
					t.Fatalf("row = %+v", row)
				}
			}
		})
	}
}

func TestQuoteSnapshotCollectsInsideWindowOfKeyDay(t *testing.T) {
	t.Parallel()
	w := &fakeWriter{}
	j := newJob(t, "", &fakeBroker{}, &fakeResolver{}, w, "2026-11-05 09:50")
	res := j.Run(context.Background(), testDay, []contracts.ExpectedKey{slotKey("0945")})
	if res.Err != nil || len(w.calls) != 1 || len(w.calls[0]) != 3 {
		t.Fatalf("res = %+v, writes = %v", res, w.calls)
	}
}

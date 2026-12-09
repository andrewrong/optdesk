package quotesnapshot

import (
	"context"
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// reasoned is what the runner reads off a job error to name the reason of the run it records.
type reasoned interface {
	error
	ReasonCode() string
}

// covers: A3
func TestPassedSlotRecordsMissedWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, now string }{
		{"after grace", "2026-11-05 09:56"},
		{"later in the day", "2026-11-05 15:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := newJob(t, "", &fakeBroker{}, &fakeResolver{}, &fakeWriter{}, tc.now)
			res := j.Run(context.Background(), testDay, []contracts.ExpectedKey{slotKey("0945")})
			if res.Err == nil || res.Err.Kind() != contracts.NoValue {
				t.Fatalf("err = %v, want no_value", res.Err)
			}
			r, ok := errors.AsType[reasoned](res.Err)
			if !ok || r.ReasonCode() != "missed_window" {
				t.Fatalf("err %v carries no reason missed_window", res.Err)
			}
		})
	}
}

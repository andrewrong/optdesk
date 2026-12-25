package ivhistory

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// markLedger keeps the marks of the keys; the runner of one key calls nothing else of the ledger for this job.
type markLedger struct {
	store.OpsLedger
	marks map[contracts.ExpectedKey]store.PresentStatus
}

func (markLedger) RecordRun(context.Context, store.Run) error { return nil }

func (l markLedger) MarkPresent(_ context.Context, _ contracts.Day, k contracts.ExpectedKey, s store.PresentStatus) error {
	l.marks[k] = s
	return nil
}

// Run by the runner before the window closes, a placeholder day is marked no_value, and a marked key is not run again.
// The second run is over the stored bad_input.
func TestJpFloorDayIsAnsweredByTheRunner(t *testing.T) {
	t.Parallel()
	// covers: A3
	j := buildEntry(t, fixed(sampleBars(t, "9501")...), &memReadings{}, contractEntry("JP", "STK", "9501", "JPY"))
	clk := clockwork.NewFakeClockAt(sampleClock{}.Now())
	key := keysOf("9501")[0]
	for attempt := 1; attempt <= 2; attempt++ {
		ledger := markLedger{marks: map[contracts.ExpectedKey]store.PresentStatus{}}
		closeAt := clk.Now().Add(12 * time.Hour)
		rec, err := reconcile.NewKeyRunner(ledger, nil, clk).
			RunKey(context.Background(), j, sampleDay, key, attempt, closeAt, closeAt.Add(time.Hour), "")
		if err != nil {
			t.Fatal(err)
		}
		if ledger.marks[key] != store.StatusNoValue || rec.ReasonCode != "placeholder implied volatility" || rec.ErrorCode != "" {
			t.Fatalf("run %d: mark %q, record %+v, want no_value", attempt, ledger.marks[key], rec)
		}
	}
}

package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// rateJob is a fakeJob that declares the largest share of expected contracts that may be missing.
type rateJob struct {
	*fakeJob
	max float64
}

func (j rateJob) MissingRateMax() float64 { return j.max }

func TestPresentByMissingRatio(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		returned, usable int
		present          bool
	}{
		{"exactly 1% missing is present", 200, 198, true},
		{"nothing missing is present", 200, 200, true},
		{"above 1% missing stays open", 200, 197, false},
		{"most missing stays open", 100, 1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// covers: A3
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
			led := newRkLedger()
			job := rateJob{
				fakeJob: &fakeJob{results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Returned: tc.returned, Usable: tc.usable}}},
				max:     0.01,
			}
			closeAt := clk.Now().Add(time.Hour)
			if _, err := NewKeyRunner(led, nil, clk).RunKey(context.Background(), job, rkDay, keyA, 1, closeAt, closeAt.Add(time.Hour), ""); err != nil {
				t.Fatal(err)
			}
			present, _ := led.Present(context.Background(), rkDay)
			if got := present[keyA] == store.StatusPresent; got != tc.present {
				t.Fatalf("present = %v, want %v", present, tc.present)
			}
		})
	}
}

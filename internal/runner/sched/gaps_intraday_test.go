package sched

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

func fxDailyContract() completeness.Contract {
	return completeness.Contract{
		Dataset: "obs.fx_rate", Currency: completeness.JPY, Scope: completeness.ScopeMarket, Zone: completeness.ZoneDisplay,
		Expected: completeness.Expected{Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily, Start: "2025-11-24",
			Subjects: []completeness.Subject{{ID: "USDJPY"}}},
		Fetch: completeness.Fetch{Source: "ibkr_midpoint", Backfillable: true}, Class: completeness.ClassBars,
	}
}

// covers: A5
func TestFailedIntradaySlotDoesNotGapDailyRate(t *testing.T) {
	t.Parallel()
	slot := contracts.ExpectedKey{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY@1000"}
	for _, tc := range []struct {
		name      string
		dailyRow  bool
		wantGaps  int
		wantState string
	}{
		{"usable daily rate on the day", true, 0, ""},
		{"no daily rate on the day", false, 1, gapExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			r := newGapRig(tickerStart)
			r.ops.windows["obs.fx_rate"] = gapClose
			run := retryRun
			run.Day, run.Key, run.ID = gapDay, slot, "slot1"
			r.ops.runs[gapDay] = append(r.ops.runs[gapDay], run)
			st := observationmem.NewMemory(nil)
			if tc.dailyRow {
				row := completeness.Stored{
					Key:    completeness.Key{Dataset: "obs.fx_rate", Subject: "USDJPY", Day: completeness.ObservationDay(gapDay)},
					Source: "ibkr_midpoint", FetchedAt: tickerStart, Status: completeness.StatusOK, Value: "155.10",
				}
				if err := st.WriteRaw(ctx, []completeness.Stored{row}); err != nil {
					t.Fatal(err)
				}
			}
			syn := NewKeyGapSyncer(r.ops, r.led, r.clk)
			WithGapReader(syn, reconcile.ContractGaps{Contracts: []completeness.Contract{fxDailyContract()}, Store: st})
			if err := syn.SyncKeys(ctx, gapDay); err != nil {
				t.Fatal(err)
			}
			got := r.led.gaps()
			if len(got) != tc.wantGaps {
				t.Fatalf("gaps = %+v, want %d", got, tc.wantGaps)
			}
			if tc.wantGaps == 1 && (got[0] != store.Gap{DatasetID: "obs.fx_rate", Day: gapDay, Reason: tc.wantState}) {
				t.Fatalf("gap = %+v", got[0])
			}
		})
	}
}

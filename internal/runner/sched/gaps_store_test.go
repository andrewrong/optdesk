package sched

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

// accountContract is a present-only contract like that of account.capture: one key per weekday.
func accountContract() completeness.Contract {
	return completeness.Contract{
		Dataset: "account.capture",
		Scope:   completeness.ScopeHousehold,
		Expected: completeness.Expected{
			Calendar: completeness.WeekdayCalendar{}, Frequency: completeness.Daily, Start: "2025-11-24",
			Subjects: []completeness.Subject{{ID: "daily"}},
		},
		Fetch: completeness.Fetch{Source: "ibkr_gateway"},
		Class: completeness.ClassGatewaySnap,
	}
}

func TestOtherSourceRowClosesNotBackfillableGap(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := newGapRig(tickerStart)
	st := observationmem.NewMemory(nil)
	syn := NewKeyGapSyncer(r.ops, r.led, r.clk)
	WithGapReader(syn, reconcile.ContractGaps{Contracts: []completeness.Contract{accountContract()}, Store: st})
	nb := store.Gap{DatasetID: "account.capture", Day: gapDay, Reason: "not_backfillable"}
	if err := r.led.PutGap(ctx, nb); err != nil {
		t.Fatal(err)
	}

	if err := syn.SyncKeys(ctx, gapDay); err != nil {
		t.Fatal(err)
	}
	if got := r.led.gaps(); !slices.Equal(got, []store.Gap{nb}) {
		t.Fatalf("with no valid row the not_backfillable gap must stay open, gaps = %+v", got)
	}

	flex := completeness.Stored{
		Key:    completeness.Key{Dataset: "account.capture", Subject: "daily", Day: completeness.ObservationDay(gapDay)},
		Source: "ibkr_flex", FetchedAt: tickerStart.Add(time.Hour), Status: completeness.StatusOK, Value: "125000.00",
	}
	if err := st.WriteRaw(ctx, []completeness.Stored{flex}); err != nil {
		t.Fatal(err)
	}
	if err := syn.SyncKeys(ctx, gapDay); err != nil {
		t.Fatal(err)
	}
	for _, g := range r.led.gaps() {
		if g.DatasetID == "account.capture" && g.Day == gapDay {
			t.Fatalf("a valid Flex row of the day must close the gap, still open: %+v", g)
		}
	}
}

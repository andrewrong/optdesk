package optioncand

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A7
// An empty currency is not USD: the rows of both rights are blocked no_currency and marked, and never ranked.
func TestEmptyCurrencyRejectedNotUsd(t *testing.T) {
	t.Parallel()
	put := only(t, evalIn("", baseInput()))
	wantGate(t, put, "quote", compute.GateBlock, "no_currency")
	if put.Status != "blocked" || put.Rank != 0 || !hasMark(put, "no_currency") {
		t.Errorf("put status %s rank %d marks %v", put.Status, put.Rank, put.Marks)
	}
	call := only(t, evalIn("", callInput()))
	wantGate(t, call, "quote", compute.GateBlock, "no_currency")
	if call.Status != "blocked" || call.Rank != 0 || !hasMark(call, "no_currency") {
		t.Errorf("call status %s rank %d marks %v", call.Status, call.Rank, call.Marks)
	}
	for _, cur := range []string{"USD", "JPY"} {
		row := only(t, evalIn(cur, baseInput()))
		if hasMark(row, "no_currency") || gateOf(t, row, "quote").Reason == "no_currency" {
			t.Errorf("currency %s: row %+v", cur, row)
		}
	}
}

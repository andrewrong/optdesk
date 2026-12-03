package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	optionledgerjob "github.com/andrewrong/optdesk/internal/jobs/optionledger"
	"github.com/andrewrong/optdesk/internal/runner"
)

type boundedJob interface {
	contracts.Job
	runner.Scheduled
	RunBound() time.Duration
}

// TestStatementCaptureStartsAfterLedgerBound assembles the real option_ledger and statement_capture jobs from their
// embedded manifests: the two jobs have no dependency field, so statement_capture may only start once the ledger
// of the same session close has finished or been cut at its run bound.
func TestStatementCaptureStartsAfterLedgerBound(t *testing.T) {
	t.Parallel()
	st := &ledgerFakeStore{}
	lj, err := optionledgerjob.New(optionledgerjob.OptionLedgerStores{Ledger: st, Read: st}, optionledgerjob.OptionLedgerConfig{}, fakeClock{})
	if err != nil {
		t.Fatalf("option_ledger: %v", err)
	}
	r := newStatementRig(t, statementEnv, statementBook)
	jc := &jobCtx{f: &jobFactory{d: r.a.deps, clk: fakeClock{}}, cal: openCalendar{}, extra: &closerSet{}}
	sj, reason, err := jobFamilies[jobStatementCapture].build(t.Context(), r.a, jc)
	if err != nil || reason != "" || sj == nil {
		t.Fatalf("statement_capture: reason %q err %v; log %s", reason, err, r.log)
	}
	ledger, ok := lj.(boundedJob)
	if !ok {
		t.Fatal("option_ledger has no schedule and run bound")
	}
	capture, ok := sj.(boundedJob)
	if !ok {
		t.Fatal("statement_capture has no schedule and run bound")
	}
	lCal, lAnchor, _, lOff := ledger.Schedule()
	sCal, sAnchor, _, sOff := capture.Schedule()
	if lCal != sCal || lAnchor != sAnchor {
		t.Fatalf("ledger slot %s/%s, capture slot %s/%s: not the same anchor", lCal, lAnchor, sCal, sAnchor)
	}
	if end := lOff + ledger.RunBound(); sOff < end {
		t.Errorf("statement_capture offset %v starts before option_ledger ends at %v (offset %v + bound %v)", sOff, end, lOff, ledger.RunBound())
	}
	if sOff >= 24*time.Hour {
		t.Errorf("statement_capture offset %v is a day or more after the close", sOff)
	}
}

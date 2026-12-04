package optionledger

import "testing"

func TestOptionLedgerOptsIntoEmptyRetry(t *testing.T) {
	t.Parallel()
	j, _ := build(t, nil, nil)
	er, ok := any(j).(interface{ EmptyRetryCap() int })
	if !ok || er.EmptyRetryCap() < 2 {
		t.Fatalf("EmptyRetryCap missing or below 2 (ok %v): an empty day must be retried a bounded number of times", ok)
	}
}

package sched

import "testing"

func TestGapsNoneForLedgerDatasets(t *testing.T) {
	t.Parallel()
	// covers: A8
	r := newGapRig(tickerStart)
	r.addRun(retryRun)
	WithLedgerDatasets(r.syn, func(dataset string) bool { return dataset == gapKey.DatasetID })

	r.sync(t, nil)

	r.wantGap(t, "")
}

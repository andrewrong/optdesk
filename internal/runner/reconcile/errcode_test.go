package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// factErr is a permanent error of a source that answered the series is not listed.
type factErr struct{ kindErr }

func (factErr) DataFact() bool { return true }

func runErrCode(t *testing.T, err contracts.TypedError) store.Run {
	t.Helper()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
	k, _ := newLogRunner(clk)
	job := &advJob{fakeJob: &fakeJob{id: "j1"}, clk: clk, res: contracts.JobResult{Err: err}}
	rec, runErr := k.RunKey(context.Background(), job, rkDay, keyA, 1, time.Time{}, time.Time{}, "")
	if runErr != nil {
		t.Fatal(runErr)
	}
	return rec
}

func TestDataFactStaysPermanent(t *testing.T) {
	t.Parallel()
	rec := runErrCode(t, factErr{kindErr{kind: contracts.Permanent}})
	if rec.ErrorCode != string(contracts.Permanent) {
		t.Fatalf("error code %q, want permanent for a confirmed data fact", rec.ErrorCode)
	}
}

func TestNonFactErrorIsRetriableFault(t *testing.T) {
	// covers: A2
	t.Parallel()
	rec := runErrCode(t, kindErr{kind: contracts.Permanent})
	if rec.ErrorCode != "fault" {
		t.Fatalf("error code %q, want fault: a permanent error that is no data fact is a fault", rec.ErrorCode)
	}
}

func TestNonFactErrorIsRetriableFaultByBackfill(t *testing.T) {
	t.Parallel()
	l := bfSetup(bfDay, keyA)
	l.runs[bfDay] = []store.Run{{ID: "2026-11-04|ds|a|1", Day: bfDay, Key: keyA, Status: store.RunDone, ErrorCode: "fault"}}
	up := upJob(keyA)
	if _, err := forceRec(l, afterClose(), up).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{Job: "up"}); err != nil {
		t.Fatal(err)
	}
	if len(up.calls) != 1 {
		t.Fatalf("job ran %d times after a fault run, want 1: a deployed fix must take effect", len(up.calls))
	}
}

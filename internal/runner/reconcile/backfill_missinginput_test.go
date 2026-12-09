package reconcile

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// miErr is a retryable ending of a key whose input is missing: it carries the marker method of
// contracts.MissingInputError.
type miErr struct{ kindErr }

func (miErr) MissingInput() bool { return true }

var miEnd = contracts.JobResult{Err: miErr{kindErr{kind: contracts.Retryable}}}

// miResults maps keys to ends in order; keys beyond the ends end usable.
func miResults(keys []contracts.ExpectedKey, ends ...contracts.JobResult) map[contracts.ExpectedKey]contracts.JobResult {
	out := map[contracts.ExpectedKey]contracts.JobResult{}
	for i, k := range keys {
		out[k] = unUsable
		if i < len(ends) {
			out[k] = ends[i]
		}
	}
	return out
}

func noNotReached(t *testing.T, res runner.BackfillResult) {
	t.Helper()
	for _, line := range res.Keys {
		if line.Group == runner.GroupNotReached {
			t.Fatalf("line %+v", line)
		}
	}
}

func TestBackfillMissingInputDoesNotStopJob(t *testing.T) {
	t.Parallel()
	// covers: A1
	keys := unKeys("ds", 8)
	l := bfSetup(bfDay, keys...)
	job := &fakeJob{keys: keys, results: miResults(keys, miEnd, miEnd, miEnd, miEnd, miEnd)}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 8 {
		t.Fatalf("calls %v, want 8", job.calls)
	}
	noNotReached(t, res)
}

func TestBackfillThreeRetryableStillBrokerSilent(t *testing.T) {
	t.Parallel()
	keys := unKeys("ds", 6)
	l := bfSetup(bfDay, keys...)
	job := &fakeJob{keys: keys, results: miResults(keys, miEnd, unRetry, unRetry, unRetry, unRetry, unRetry)}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 4 {
		t.Fatalf("calls %v, want 4", job.calls)
	}
	for i, k := range keys[4:] {
		if line := lineOf(t, res, k); line.Group != runner.GroupNotReached || line.ReasonCode != "broker_silent" {
			t.Fatalf("key %d line %+v", i+4, line)
		}
	}
}

func TestBackfillMissingInputResetsUnansweredCount(t *testing.T) {
	t.Parallel()
	// covers: A3
	keys := unKeys("ds", 8)
	l := bfSetup(bfDay, keys...)
	job := &fakeJob{keys: keys, results: miResults(keys, unRetry, unRetry, miEnd, unRetry, unRetry, unRetry, unRetry, unRetry)}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 6 {
		t.Fatalf("calls %v, want 6", job.calls)
	}
	for _, k := range keys[6:] {
		if line := lineOf(t, res, k); line.Group != runner.GroupNotReached || line.ReasonCode != "broker_silent" {
			t.Fatalf("line %+v", line)
		}
	}
}

func TestBackfillRerunMissingInputDoesNotStopJob(t *testing.T) {
	t.Parallel()
	// covers: A4
	keys := unKeys("ds", 6)
	l := bfSetup(bfDay, keys...)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{}
	for _, k := range keys {
		l.present[bfDay][k] = store.StatusPresent
	}
	job := &fakeJob{keys: keys, results: miResults(keys, miEnd, miEnd, miEnd, miEnd)}
	res, err := forceRec(l, afterClose(), job).BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.calls) != 6 {
		t.Fatalf("calls %v, want 6", job.calls)
	}
	noNotReached(t, res)
}

func TestBackfillMissingInputKeyStaysOpen(t *testing.T) {
	t.Parallel()
	keys := unKeys("ds", 1)
	l := bfSetup(bfDay, keys...)
	job := &fakeJob{keys: keys, results: miResults(keys, miEnd)}
	rec := forceRec(l, afterClose(), job)
	res, err := rec.BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if line := lineOf(t, res, keys[0]); line.ErrorCode != "retryable" || line.Group != runner.GroupRan {
		t.Fatalf("line %+v", line)
	}
	if rows := l.runs[bfDay]; len(rows) != 1 || rows[0].ErrorCode != "retryable" || l.marks.Load() != 0 {
		t.Fatalf("rows %+v marks %d", rows, l.marks.Load())
	}
	job.results = miResults(keys, unUsable)
	res, err = rec.BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if line := lineOf(t, res, keys[0]); line.ErrorCode != "" || line.Group != runner.GroupRan {
		t.Fatalf("second line %+v", line)
	}
}

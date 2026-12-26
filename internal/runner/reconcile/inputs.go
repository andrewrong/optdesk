package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	// reasonInputWaiting is the ReasonCode of the Run that RunKey returns for a key whose input key is not marked
	// yet: nothing was run, recorded or marked; the key stays as it was and is asked again on a later turn.
	reasonInputWaiting = "input_waiting"
	// reasonInputUnfillable is the prefix of the reason of a key that inherits unfillable from an input key; the
	// rest is the dataset of that input.
	reasonInputUnfillable = "input_unfillable:"
)

// inputDeclarer is the optional method of a job whose job.toml declares inputs: Inputs gives the keys of the same
// day that the figure of key reads. An input that is not in the plan of the day does not exist and is ignored.
type inputDeclarer interface {
	Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey
}

// inputGater is the optional method of an inputDeclarer whose runs do not wait for all its inputs: Gates gives those
// without which the figure of key is not run. The others only wake it.
type inputGater interface {
	Gates(key contracts.ExpectedKey) []contracts.ExpectedKey
}

// gatesOf are the inputs of key that hold back a run of it.
func gatesOf(job contracts.Job, key contracts.ExpectedKey) []contracts.ExpectedKey {
	if g, ok := job.(inputGater); ok {
		return g.Gates(key)
	}
	if d, ok := job.(inputDeclarer); ok {
		return d.Inputs(key)
	}
	return nil
}

// waitingRun is the Run RunKey returns for a key that waits for an input.
func waitingRun(day contracts.Day, key contracts.ExpectedKey) store.Run {
	return store.Run{Day: day, Key: key, Status: store.RunDone, ReasonCode: reasonInputWaiting}
}

// preflight decides before a run starts whether the key is run at all: it is ended unfillable (the key's own
// window or outage, or an input's), or it waits for an input, or done is false and the job runs.
func (k *keyRunner) preflight(
	ctx, wctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey, attempt int, now time.Time,
) (rec store.Run, done bool, err error) {
	if errors.Is(context.Cause(ctx), shared.ErrFenceLost) {
		return store.Run{}, true, shared.ErrFenceLost // nothing is written without the fence, not even the start row
	}
	why := k.unfillable(ctx, job, day, key, now)
	// The inputs of a ledger job are judged by its ledger, at the run.
	if _, ledger := ledgeredOf(job); why == "" && !ledger {
		var wait bool
		if why, wait, err = k.inputVerdict(ctx, job, day, key); err != nil {
			return store.Run{}, true, err
		}
		if wait {
			k.board().setMissing(day, key, true)
			return waitingRun(day, key), true, nil
		}
	}
	if why == "" {
		return store.Run{}, false, nil
	}
	rec, err = k.endUnfillable(wctx, job, day, key, attempt, why)
	return rec, true, err
}

// inputVerdict reads the state of the input keys of key: why is input_unfillable:<dataset> when one of them can
// never be filled (it wins over waiting), wait is true when one is not marked yet.
func (k *keyRunner) inputVerdict(ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey) (why string, wait bool, err error) {
	inputs := gatesOf(job, key)
	if len(inputs) == 0 {
		return "", false, nil
	}
	if snaps := daySnapsOf(ctx); snaps != nil {
		v, err := snaps.view(ctx, day)
		if err != nil {
			return "", false, err
		}
		why, wait = inputsState(inputs, v.expected, v.rawPresent, func(in contracts.ExpectedKey) string {
			return newestOf(v.byKey[in])
		})
		return why, wait, nil
	}
	planned, _, err := k.ops.Expected(ctx, day)
	if err != nil {
		return "", false, err
	}
	present, err := k.ops.Present(ctx, day)
	if err != nil {
		return "", false, err
	}
	runs, err := k.ops.Runs(ctx, day)
	if err != nil {
		return "", false, err
	}
	why, wait = inputsState(inputs, planned, present, func(in contracts.ExpectedKey) string { return newestReason(runs, in) })
	return why, wait, nil
}

// inputsState judges the input keys: why is input_unfillable:<dataset> when one can never be filled, wait when one
// is not marked yet. newest gives the reason of the newest run row of a key.
func inputsState(
	inputs, planned []contracts.ExpectedKey, present map[contracts.ExpectedKey]store.PresentStatus, newest func(contracts.ExpectedKey) string,
) (why string, wait bool) {
	for _, in := range inputs {
		if !containsKey(planned, in) {
			continue
		}
		switch status, marked := present[in]; {
		case !marked:
			wait = true
		case status == store.StatusNoValue && unfillableReason(newest(in)):
			return reasonInputUnfillable + in.DatasetID, false
		}
	}
	return "", wait
}

// feedsOf are, by job id, the other jobs of the plan whose keys the keys of the job read.
func feedsOf(p plan) map[string]map[string]bool {
	feeds := map[string]map[string]bool{}
	for _, k := range p.keys {
		job := p.job[k]
		d, ok := job.(inputDeclarer)
		if !ok {
			continue
		}
		for _, in := range d.Inputs(k) {
			from := p.job[in]
			if from == nil || from.ID() == job.ID() {
				continue
			}
			if feeds[job.ID()] == nil {
				feeds[job.ID()] = map[string]bool{}
			}
			feeds[job.ID()][from.ID()] = true
		}
	}
	return feeds
}

func containsKey(keys []contracts.ExpectedKey, k contracts.ExpectedKey) bool {
	return slices.Contains(keys, k)
}

// newestReason is the reason of the newest run row of k, "" when it has none.
func newestReason(runs []store.Run, k contracts.ExpectedKey) string {
	var own []store.Run
	for _, r := range runs {
		if r.Key == k {
			own = append(own, r)
		}
	}
	return newestOf(own)
}

// newestOf is the reason of the newest of the run rows of one key, "" when it has none; of equal ends the later row wins.
func newestOf(runs []store.Run) string {
	var newest store.Run
	for i, r := range runs {
		if i == 0 || !r.FinishedAt.Before(newest.FinishedAt) {
			newest = r
		}
	}
	return newest.ReasonCode
}

// inheritedUnfillable reports whether code is the reason of a key that inherited unfillable.
func inheritedUnfillable(code string) bool { return strings.HasPrefix(code, reasonInputUnfillable) }

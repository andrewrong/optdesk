package reconcile

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	// reasonWindowPassed is the reason of a key of a live job asked for after its window closed: the quotes of
	// that window can no longer be read, so the key is unfillable and the job is not run.
	reasonWindowPassed = "window_passed"
	// reasonOutage is the reason of a key of a live job asked for while the gateway was down or the broker not
	// reachable: unfillable, and the job is not run.
	reasonOutage = "outage"
)

// unfillableReason reports whether code is a reason of an unfillable key: window_passed, outage, or an inherited one.
func unfillableReason(code string) bool {
	return code == reasonWindowPassed || code == reasonOutage || inheritedUnfillable(code)
}

// GatewayCheck is shared.GatewayCheck: the check the key runner asks before it runs a live job.
type GatewayCheck = shared.GatewayCheck

// gatewayChecks is a side table (the key runner is built before the check is known), like attemptLedgers.
var gatewayChecks sync.Map // *keyRunner -> GatewayCheck

// WithGatewayCheck makes a key runner built by this package end the keys of live jobs unfillable(outage) while
// the check says the gateway is down. Any other value, and a nil check, leave it unchanged.
func WithGatewayCheck(kr any, g GatewayCheck) {
	if k, ok := kr.(*keyRunner); ok && g != nil {
		gatewayChecks.Store(k, g)
	}
}

// unfillable decides, before a run starts, whether the key can no longer be filled: "" when it can (or the job
// is not live), reasonWindowPassed after the key's window, reasonOutage while the gateway is down.
func (k *keyRunner) unfillable(ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey, now time.Time) string {
	live, ok := job.(runner.Live)
	if !ok {
		return ""
	}
	if until, known := live.LiveUntil(string(day), key.SubjectKey); known && now.After(until) {
		return reasonWindowPassed
	}
	if g, ok := gatewayChecks.Load(k); ok && g.(GatewayCheck).Down(ctx) {
		return reasonOutage
	}
	return ""
}

// endUnfillable ends the key without running the job: one finished run row with the reason and no error code (no
// task-fault alert reads it) and the mark no_value, which the coverage reads as unfillable.
func (k *keyRunner) endUnfillable(
	ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey, attempt int, why string,
) (store.Run, error) {
	now := k.clk.Now()
	rec := store.Run{
		ID: runID(day, key, attempt), Day: day, Key: key, Status: store.RunDone,
		HeartbeatAt: now, FinishedAt: now, ReasonCode: why,
	}
	if err := k.ops.RecordRun(ctx, rec); err != nil {
		return rec, err
	}
	k.logFinished(ctx, job, key, attempt, now, rec, nil)
	return rec, k.ops.MarkPresent(ctx, day, key, store.StatusNoValue)
}

// runID is the id of run number attempt of a key.
func runID(day contracts.Day, key contracts.ExpectedKey, attempt int) string {
	return fmt.Sprintf("%s|%s|%s|%d", day, key.DatasetID, key.SubjectKey, attempt)
}

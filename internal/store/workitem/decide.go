// Package workitem holds the rules of the work ledger: from an item and what the caller knows about it, Decide gives
// the new item and whether it may run. It is pure: it reads no database and no clock
// (docs/contracts/store/workitem.md).
package workitem

import (
	"time"

	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// The types of the ledger.
type (
	Item  = workitemapi.Item
	Key   = workitemapi.Key
	State = workitemapi.State
	Store = workitemapi.Store
)

// The states of an item.
const (
	StatePending       = workitemapi.StatePending
	StateRunning       = workitemapi.StateRunning
	StateRetry         = workitemapi.StateRetry
	StateDone          = workitemapi.StateDone
	StateConfirmedNone = workitemapi.StateConfirmedNone
	StateGivenUp       = workitemapi.StateGivenUp
)

// failureWaits are the waits after the first, second, ... failure in a row; the failure after the last one gives the
// item up. All waits of this package are trial values.
var failureWaits = [...]time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour}

// noneApart is how far apart two answers "no data" must be to confirm there is none, when a later day has a value.
const noneApart = 24 * time.Hour

// A day with no later value may only not be published yet: it is asked again every tailWait, and every tailSlowWait
// once tailSlowAfter has passed since the first answer.
const (
	tailWait      = 4 * time.Hour
	tailSlowAfter = 5 * 24 * time.Hour
	tailSlowWait  = 7 * 24 * time.Hour
)

// Outcome is what an attempt ended with, when it brought no value.
type Outcome int

// The outcomes. OutcomeNone reports no attempt: the item is only judged.
const (
	OutcomeNone Outcome = iota
	// OutcomeFailed is an error of the attempt.
	OutcomeFailed
	// OutcomeNoData is the source answering explicitly that it has no data for the day.
	OutcomeNoData
	// OutcomeSourceDown is the source being disconnected, as the caller knows it.
	OutcomeSourceDown
)

// Facts is what the caller knows about an item.
type Facts struct {
	Now time.Time
	// HasValue says the day has a valid value in the store.
	HasValue bool
	// HasLaterValue says a later day of the same dataset and subject has a value.
	HasLaterValue bool
	Outcome       Outcome
	// Reply is what the source said, verbatim.
	Reply string
	// InputHash is set for a computed item: the hash of its inputs now, FormulaVersion the version of its formula.
	// HasValue then says that what the item computes is there for these inputs.
	InputHash      string
	FormulaVersion int
	// Waits are the waits after the first, second, ... failure in a row of this kind of item; nil: the default ones.
	Waits []time.Duration
	// Cutoff is the time after which an item still without its value is given up; zero: none.
	Cutoff time.Time
}

// Verdict is the judgement of Decide.
type Verdict struct {
	// Item is the item to store.
	Item Item
	// Done says nothing is left to do: the value is there, or it is confirmed that there is none.
	Done bool
	// Run says the item may be run now.
	Run bool
}

// Decide judges an item.
func Decide(it Item, f Facts) Verdict {
	v := judge(it, f)
	if pastCutoff(v.Item, f) {
		return Verdict{Item: expired(v.Item, f)}
	}
	return v
}

// pastCutoff says the item is still open although its time is over. A run within its own deadline is not cut off.
func pastCutoff(it Item, f Facts) bool {
	if f.Cutoff.IsZero() || f.Now.Before(f.Cutoff) || !open(it.State) {
		return false
	}
	return it.State != StateRunning || f.Now.After(it.Deadline)
}

// expired gives the item up and says why.
func expired(it Item, f Facts) Item {
	reason := "deadline " + f.Cutoff.Format(time.RFC3339) + " passed without the data"
	if it.SourceReply != "" {
		reason += "; last answer: " + it.SourceReply
	}
	it.State, it.NextTryAt, it.Deadline, it.SourceReply = StateGivenUp, time.Time{}, time.Time{}, reason
	return it
}

// judge applies the rules apart from the cutoff.
func judge(it Item, f Facts) Verdict {
	if f.InputHash != "" {
		it, f = byInputs(it, f)
	}
	if f.HasValue {
		it.State, it.NextTryAt, it.Deadline = StateDone, time.Time{}, time.Time{}
	}
	// The later value may appear after both answers: it confirms them without a new attempt.
	if it.State != StateDone && f.HasLaterValue && answeredApart(it) {
		it.State, it.NextTryAt, it.Deadline = StateConfirmedNone, time.Time{}, time.Time{}
	}
	switch {
	case f.Outcome == OutcomeFailed && open(it.State):
		return Verdict{Item: failed(it, f)}
	case f.Outcome == OutcomeNoData && open(it.State):
		it = noData(it, f)
		return Verdict{Item: it, Done: it.State == StateConfirmedNone}
	case f.Outcome == OutcomeSourceDown && open(it.State):
		return Verdict{Item: unfinished(attempted(it, f))}
	}
	if it.State == StateRunning && f.Now.After(it.Deadline) {
		it = unfinished(it)
	}
	switch it.State {
	case StateDone, StateConfirmedNone:
		return Verdict{Item: it, Done: true}
	case StatePending, StateRetry:
		return Verdict{Item: it, Run: !f.Now.Before(it.NextTryAt)}
	case StateRunning, StateGivenUp:
	}
	return Verdict{Item: it}
}

// byInputs applies the rule of a computed item: it is done for the inputs it was computed from, and the same ones
// never run it again; other inputs reopen a finished item, due now.
func byInputs(it Item, f Facts) (Item, Facts) {
	if it.InputHash == f.InputHash && it.FormulaVersion == f.FormulaVersion {
		f.HasValue = true
	}
	switch {
	case f.HasValue:
		it.InputHash, it.FormulaVersion = f.InputHash, f.FormulaVersion
	case !open(it.State):
		it.State, it.Attempts, it.NextTryAt = StatePending, 0, f.Now
	}
	return it, f
}

// open says the state is one with something left to do.
func open(s State) bool { return s == StatePending || s == StateRunning || s == StateRetry }

// answeredApart says the source answered "no data" twice, at least noneApart from each other.
func answeredApart(it Item) bool {
	return !it.FirstNoneAt.IsZero() && it.LastNoneAt.Sub(it.FirstNoneAt) >= noneApart
}

// attempted notes an attempt that ended without a value.
func attempted(it Item, f Facts) Item {
	it.LastTryAt, it.SourceReply, it.Deadline = f.Now, f.Reply, time.Time{}
	return it
}

func failed(it Item, f Facts) Item {
	it = attempted(it, f)
	it.Attempts++
	waits := f.Waits
	if waits == nil {
		waits = failureWaits[:]
	}
	if it.Attempts > len(waits) {
		it.State, it.NextTryAt = StateGivenUp, time.Time{}
		return it
	}
	it.State, it.NextTryAt = StateRetry, f.Now.Add(waits[it.Attempts-1])
	// The last wake of an item with a cutoff is the cutoff itself, where it is given up.
	if !f.Cutoff.IsZero() && f.Now.Before(f.Cutoff) && it.NextTryAt.After(f.Cutoff) {
		it.NextTryAt = f.Cutoff
	}
	return it
}

func noData(it Item, f Facts) Item {
	it = attempted(it, f)
	it.Attempts = 0
	if it.FirstNoneAt.IsZero() {
		it.FirstNoneAt = f.Now
	}
	it.LastNoneAt = f.Now
	since := f.Now.Sub(it.FirstNoneAt)
	switch {
	case !f.HasLaterValue && since >= tailSlowAfter:
		it.State, it.NextTryAt = StateRetry, f.Now.Add(tailSlowWait)
	case !f.HasLaterValue:
		it.State, it.NextTryAt = StateRetry, f.Now.Add(tailWait)
	case since >= noneApart:
		it.State, it.NextTryAt = StateConfirmedNone, time.Time{}
	default:
		it.State, it.NextTryAt = StateRetry, it.FirstNoneAt.Add(noneApart)
	}
	return it
}

// unfinished puts an open item back to waiting, its count and next time unchanged.
func unfinished(it Item) Item {
	it.State, it.Deadline = StatePending, time.Time{}
	if it.Attempts > 0 || !it.FirstNoneAt.IsZero() {
		it.State = StateRetry
	}
	return it
}

// Reask reopens an item confirmed without data or given up, counting from zero; other items are unchanged.
func Reask(it Item, now time.Time) Item {
	if it.State != StateConfirmedNone && it.State != StateGivenUp {
		return it
	}
	it.State, it.Attempts, it.NextTryAt = StatePending, 0, now
	it.FirstNoneAt, it.LastNoneAt = time.Time{}, time.Time{}
	return it
}

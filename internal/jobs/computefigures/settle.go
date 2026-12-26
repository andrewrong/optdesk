package computefigures

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// A reading stored as missing_input either waits for an input or is settled: the input it lacks is confirmed
// absent (or given up), or what is there is unreliable. A waiting key is a retryable failure that names the
// input; a settled one records it on the reading and ends with NoValue, so it is not retried. A later change of
// the inputs changes their hash, and the recomputes of missing readings pick it up.

const (
	paramMissingInput = "missing_input"
	paramInputState   = "input_state"
	stateAbsent       = "absent"
	stateUnreliable   = "unreliable"
)

// need is one input a figure requires, by the key its producer plans.
type need struct {
	key contracts.ExpectedKey
	// lacking: the store holds nothing of it that the figure accepts.
	lacking bool
	// part is the part of the figure the input feeds, "" for a figure without parts. The reading names why a part
	// is missing.
	part string
	// unreliable: what the store holds of it is marked bad.
	unreliable bool
}

func inputName(k contracts.ExpectedKey) string { return k.DatasetID + "|" + k.SubjectKey }

// held is what the store holds of one input.
type held struct {
	lacking, unreliable bool
	part                string
}

// needs are the declared inputs of the figure of t with what the store holds of each, keyed by inputName; an input
// the caller says nothing about is lacking.
func (r *runState) needs(t target, got map[string]held) []need {
	var out []need
	for _, k := range r.j.declared(t.rule.ID, t.subj.name) {
		h, ok := got[inputName(k)]
		out = append(out, need{key: k, lacking: !ok || h.lacking, unreliable: h.unreliable, part: h.part})
	}
	return out
}

// haveBars notes the bars of an underlying: lacking when the newest close is before floor, the oldest day the
// figure accepts.
func (r *runState) haveBars(got map[string]held, name string, newest, floor contracts.Day) {
	got[tablePriceBar+"|"+r.j.barsKey(name)] = held{lacking: newest < floor}
}

// haveSeries notes the points of one series: lacking when there is none from floor on.
func haveSeries(got map[string]held, id string, s compute.Series, floor contracts.Day) {
	got[tableSeriesPoint+"|"+id] = held{lacking: len(s) == 0 || s[len(s)-1].Day < floor}
}

// oldestAccepted is the oldest day the rule of t accepts an input of, on the day of r.
func (r *runState) oldestAccepted(t target) contracts.Day { return shiftDay(r.day, -t.rule.MaxAgeDays) }

// newestClose is the day of the newest close, "" for none.
func newestClose(closes compute.Series) contracts.Day {
	if len(closes) == 0 {
		return ""
	}
	return closes[len(closes)-1].Day
}

// causes reports whether n can be why the figure is missing: the input of a part is one only when the reading says
// the part has no input or a stale one.
func (n need) causes(tag func(name string) string) bool {
	if n.part == "" {
		return true
	}
	reason := compute.Reason(tag(n.part + ".reason"))
	return reason == compute.NoInput || reason == compute.StaleInput
}

// verdict says, for a missing reading of the reason code and the parameter texts tag, whether it is settled (state
// absent or unreliable) or waits (state ""), and on which input. It waits as long as an input that causes the gap
// can still come. ok is false when no input causes the gap: the reason is the figure's own.
func (r *runState) verdict(needs []need, code *int, tag func(string) string) (state string, on contracts.ExpectedKey, ok bool) {
	var absent, unreliable *need
	for _, n := range needs {
		switch {
		case !n.causes(tag):
		case n.unreliable:
			unreliable = &n
		case !n.lacking:
		case r.confirmedAbsent(n.key):
			absent = &n
		default:
			return "", n.key, true
		}
	}
	switch {
	case absent != nil:
		return stateAbsent, absent.key, true
	case unreliable != nil:
		return stateUnreliable, unreliable.key, true
	}
	// every input is there and the figure still says bad_input: the input itself is bad
	if len(needs) > 0 && code != nil && *code == reasonCode(compute.BadInput) {
		return stateUnreliable, needs[0].key, true
	}
	return "", on, false
}

// confirmedAbsent is inputAbsent; a failed read is a retryable failure of the run.
func (r *runState) confirmedAbsent(k contracts.ExpectedKey) bool {
	absent, err := r.inputAbsent(k)
	if err != nil {
		r.failStore(err)
	}
	return absent
}

// inputAbsent says the input is confirmed to have no value: by the ledger of the run, else by the marks of the day.
func (r *runState) inputAbsent(k contracts.ExpectedKey) (bool, error) {
	l, ok := ledgerOf(r.ctx)
	if !ok {
		return r.inputMarks()[k] == store.StatusNoValue, nil
	}
	absent, err := l.ConfirmedNone(r.ctx, r.day, k)
	if err != nil {
		return false, fmt.Errorf("computefigures: work ledger: %w", err)
	}
	return absent, nil
}

// inputMarks reads the marks of the day once. A failed read is a retryable failure of the run.
func (r *runState) inputMarks() map[contracts.ExpectedKey]store.PresentStatus {
	if r.marks != nil || r.j.stores.Marks == nil {
		return r.marks
	}
	marks, err := r.j.stores.Marks.Present(r.ctx, r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: input marks: %w", err))
		return nil
	}
	r.marks = marks
	return marks
}

// settleParams adds to ps the input a settled missing reading lacks and why.
func (r *runState) settleParams(ps paramsOf, needs []need) paramsOf {
	return func(f compute.Figure) []param {
		out := ps(f)
		if f.Status == compute.StatusOK {
			return out
		}
		code := reasonCode(f.Reason)
		state, on, _ := r.verdict(needs, &code, func(name string) string { return paramTag(out, name) })
		if state == "" {
			return out
		}
		name := inputName(on)
		return append(out, param{name: paramMissingInput, tag: &name}, param{name: paramInputState, tag: &state})
	}
}

// openMissingKey makes a key that is not done a failure of the run: retryable while it waits for an input,
// NoValue when it is settled.
func (r *runState) openMissingKey(t target, rec contracts.ReadingRecord) {
	state, on, known := r.verdict(t.needs, rec.ReasonCode, tagsOf(rec))
	what := fmt.Sprintf("computefigures: %s of %s on %s", t.rule.ID, t.subj.name, r.day)
	switch {
	case state != "":
		if r.settledErr == nil {
			r.settledErr = &typedError{kind: contracts.NoValue,
				err: fmt.Errorf("%s: %s is %s: %w", what, inputName(on), state, errMissingInput)}
		}
	case r.missingErr != nil:
	case known:
		r.missingErr = &typedError{kind: contracts.Retryable, missing: true,
			err: fmt.Errorf("%s is waiting on %s: %w", what, inputName(on), errMissingInput)}
	default:
		r.missingErr = &typedError{kind: contracts.Retryable, missing: true,
			err: ownReason(fmt.Sprintf("%s is missing: %s", what, reasonText(rec.ReasonCode)))}
	}
}

// ownReason is the cause of a key whose reading is missing with every input there: its text is the figure's
// reason alone, and it is errMissingInput like every other stored missing reading.
type ownReason string

func (e ownReason) Error() string { return string(e) }

func (e ownReason) Is(target error) bool { return target == errMissingInput }

// reasonText is the reason of the code of a stored missing reading.
func reasonText(code *int) compute.Reason {
	for _, reason := range []compute.Reason{compute.NoInput, compute.ShortHistory, compute.StaleInput,
		compute.ZeroRange, compute.BadInput} {
		if code != nil && *code == reasonCode(reason) {
			return reason
		}
	}
	return compute.NoInput
}

// tagsOf are the parameter texts of a stored reading.
func tagsOf(rec contracts.ReadingRecord) func(string) string {
	return func(name string) string { return tagParam(rec, name) }
}

// paramTag is the text of the named parameter, "" when there is none.
func paramTag(ps []param, name string) string {
	for _, p := range ps {
		if p.name == name && p.tag != nil {
			return *p.tag
		}
	}
	return ""
}

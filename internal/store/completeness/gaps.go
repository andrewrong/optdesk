package completeness

import "sort"

// GapState says what a collector may do with a gap.
type GapState string

// The states of a gap.
const (
	// GapPending is a key still inside its maximum publish lag: ask, back off, do not report it as late.
	GapPending GapState = "pending"
	// GapOverdue is a key past its lag with no proof of absence: keep backing off and show it on the page; it is
	// never given up because the source answered empty.
	GapOverdue GapState = "overdue"
	// GapAbandoned is a key past its lag with source_absent evidence that covers the day. It is not requested; a
	// valid value that appears later removes the gap.
	GapAbandoned GapState = "abandoned"
)

// Gap is one expected observation that has no valid value.
type Gap struct {
	Key      Key
	State    GapState
	Evidence *Evidence
}

// Requestable reports whether a catch-up, repair or backfill should ask the source for the gap now.
func (g Gap) Requestable() bool { return g.State != GapAbandoned }

// Gaps is the pure function of the design: expected observations minus the valid values among stored. A row of any
// source counts (the derived view of a key is complete when one source has a value), and no ledger is read: an
// attempt, a backoff or an old completion mark changes nothing here. The result is sorted by subject then day.
func Gaps(c Contract, asOf ObservationDay, stored []Stored) []Gap {
	valid := c.Valid
	if valid == nil {
		valid = DefaultValid
	}
	have := make(map[Key]bool, len(stored))
	absent := make(map[Key]*Evidence)
	for i := range stored {
		s := stored[i]
		switch {
		case valid(s):
			have[s.Key] = true
		case s.Status == StatusSourceAbsent && s.Evidence != nil && s.Evidence.Covers(s.Key.Day):
			absent[s.Key] = s.Evidence
		}
	}
	var out []Gap
	for _, k := range ExpectedKeys(c, asOf) {
		if have[k] {
			continue
		}
		out = append(out, Gap{Key: k, State: stateOf(c, asOf, k, absent[k]), Evidence: absent[k]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Day < b.Day
	})
	return out
}

// stateOf applies the give-up rule: only evidence plus a day past the maximum publish lag abandons a key.
func stateOf(c Contract, asOf ObservationDay, k Key, ev *Evidence) GapState {
	deadline := c.Deadline(k.Day)
	if deadline == "" || asOf <= deadline {
		return GapPending
	}
	if ev != nil {
		return GapAbandoned
	}
	return GapOverdue
}

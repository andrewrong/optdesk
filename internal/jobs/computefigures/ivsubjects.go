package computefigures

import (
	"slices"
)

// ivStatNames are the names the IV rank and percentile are planned for: the underlyings with option rows and the
// ETFs and indexes of the manifest (iv_history collects their IBKR series), sorted and without a repeat. An instance
// of a market plans the names of its own calendar only.
func (j *job) ivStatNames(subs []subject) []string {
	names := make([]string, 0, len(subs))
	for _, s := range subs {
		names = append(names, s.name)
	}
	for calendar, list := range j.m.IvSubjects {
		if j.scope != nil && !j.scope.m.Takes(calendar) {
			continue
		}
		names = append(names, list...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// isIvStatKey is true for the key of the IV rank or the IV percentile of an underlying.
func (j *job) isIvStatKey(name, kind string) bool {
	return kind == kindUnderlying && name != "" && (name == j.m.IvrIbkr || name == j.m.IvpIbkr)
}

// ivStatTarget is the target of an IV rank or percentile key: it needs no option rows, only the stored IBKR series.
func (j *job) ivStatTarget(name, subj string) target {
	return target{rule: j.rule[name], subj: subject{kind: kindUnderlying, name: subj}}
}

package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/store"
)

type gapKey struct{ job, dataset, day string }

func keyOf(g store.Gap) gapKey { return gapKey{g.JobID, g.DatasetID, string(g.Day)} }

// track updates what the notifier knows of reported gaps from one read of the source and returns
// nothing; a reported gap that is cleared, or that the source no longer lists as open, becomes
// pending exactly once. The state lives in memory: a restart forgets gaps cleared meanwhile.
func (n *notifier) track(all []store.Gap) {
	open := map[gapKey]store.Gap{}
	for _, g := range all {
		k := keyOf(g)
		switch {
		case g.ClearedAt.IsZero():
			open[k] = g
			delete(n.told, k) // the key opened again: its next clearing is told again
		case !g.ReportedAt.IsZero() && !n.told[k]:
			n.pending[k] = g
		}
	}
	for k, g := range n.known {
		if _, still := open[k]; !still && !n.told[k] {
			n.pending[k] = g
		}
	}
	n.known = map[gapKey]store.Gap{}
	for k, g := range open {
		if !g.ReportedAt.IsZero() {
			n.known[k] = g
		}
	}
}

// recoveredText has one line per recovered gap, at most maxLines; it returns the gaps printed.
func (n *notifier) recoveredText() (string, []gapKey) {
	keys := make([]gapKey, 0, len(n.pending))
	for k := range n.pending {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.day != b.day {
			return a.day < b.day
		}
		return a.dataset+a.job < b.dataset+b.job
	})
	keys = keys[:min(len(keys), maxLines)]
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		subject := "dataset " + k.dataset
		if k.dataset == "" {
			subject = "job " + k.job
		}
		lines = append(lines, fmt.Sprintf("optdesk: recovered %s day %s", subject, k.day))
	}
	return strings.Join(lines, "\n"), keys
}

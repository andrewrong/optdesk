package computefigures

import (
	"fmt"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The gate: a figure is computed only when the hash of what decides it differs from the rows_sha256 of its
// stored reading. The hash covers the input rows and every rule the figure is computed with (version and
// parameters), so a change of either computes it again.

// inputHash is the rows_sha256 of a reading: the lines of its inputs and the whole of each rule named.
func (j *job) inputHash(lines []string, rules ...string) string {
	all := slices.Clone(lines)
	for _, id := range rules {
		all = append(all, fmt.Sprintf("formula|%+v", j.rule[id]))
	}
	return hashLines(all)
}

// discarded remembers, for the life of the job, the input hash of each reading whose computed missing answer was
// not written because the stored ok is kept: the stored row cannot carry that hash, and the same inputs must not
// be computed again.
type discarded struct {
	mu     sync.Mutex
	hashes map[string]string
}

func discardedKey(name, kind, subj string, day contracts.Day) string {
	return name + "|" + kind + "|" + subj + "|" + string(day)
}

func (d *discarded) put(key, hash string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.hashes == nil {
		d.hashes = map[string]string{}
	}
	d.hashes[key] = hash
}

func (d *discarded) has(key, hash string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hashes[key] == hash
}

// unchanged reports that the stored reading of t on the day of r was made from the inputs of hash: the key is
// then accounted for, and nothing is to be computed or written. A failed read is recorded and reported as
// unchanged too, so that nothing is computed from a store that cannot be read.
func (r *runState) unchanged(t target, hash string) bool {
	prev, err := r.j.stores.Readings.LatestReadings(r.ctx, t.rule.ID, t.subj.kind, t.subj.name, r.day, r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: readings: %w", err))
		return true
	}
	if len(prev) == 0 {
		return false
	}
	p := prev[len(prev)-1]
	if p.State == "missing_input" {
		// what was waited for may be confirmed absent by now: the reading then has to say so.
		if state, _, _ := r.verdict(t.needs, p.ReasonCode, tagsOf(p)); state != tagParam(p, paramInputState) {
			return false
		}
	}
	switch {
	case p.RowsSha256 == hash && p.Version >= t.rule.Version:
		r.counted(t, p)
	case p.State == "ok" && r.j.discarded.has(discardedKey(t.rule.ID, t.subj.kind, t.subj.name, r.day), hash):
		r.usable++
	default:
		return false
	}
	return true
}

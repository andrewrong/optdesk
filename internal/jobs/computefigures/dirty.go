package computefigures

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// rv20Window is the number of outputs one input bar of an RV20 figure reaches: its own and the 19 after it.
const rv20Window = 20

// InputObs is one observation a figure reads: the input key, the observation day, the value as text and the
// time the store last wrote it.
type InputObs struct {
	Key       string
	Day       contracts.Day
	Value     string
	UpdatedAt time.Time
}

// Fingerprint is the hash of the input's value and updated_at; either one changing changes it.
func Fingerprint(o InputObs) string {
	h := sha256.New()
	h.Write([]byte(o.Key + "\n" + string(o.Day) + "\n" + o.Value + "\n" + o.UpdatedAt.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(h.Sum(nil))
}

// OutputKey names one output reading: the key of the figure and its as-of day.
type OutputKey struct {
	Key string
	Day contracts.Day
}

// AffectedFunc lists the outputs an input observation reaches.
type AffectedFunc func(in InputObs) []OutputKey

// Rv20Affected is the AffectedFunc of an RV20 figure over the given session days (sorted): the bar reaches the
// outputs of its own session and the 19 sessions after it, no others.
func Rv20Affected(outKey string, sessions []contracts.Day) AffectedFunc {
	return func(in InputObs) []OutputKey {
		i := sort.Search(len(sessions), func(k int) bool { return sessions[k] >= in.Day })
		var out []OutputKey
		for k := i; k < len(sessions) && k < i+rv20Window; k++ {
			out = append(out, OutputKey{Key: outKey, Day: sessions[k]})
		}
		return out
	}
}

type dirtyEntry struct {
	last     time.Time     // the latest time the output was marked
	notAfter contracts.Day // the earliest day the output may run: the latest input day marked
}

// Invalidator marks output keys dirty when the fingerprint of an input changes. It debounces: an output is
// released only after quiet has passed since it was last marked, once, however often it was marked. It is safe
// for concurrent use.
type Invalidator struct {
	mu       sync.Mutex
	quiet    time.Duration
	seen     map[string]string // input key|day -> fingerprint
	pending  map[OutputKey]dirtyEntry
	affected AffectedFunc
}

// NewInvalidator is an Invalidator with the given debounce quiet time and dependency function.
func NewInvalidator(quiet time.Duration, affected AffectedFunc) *Invalidator {
	return &Invalidator{quiet: quiet, affected: affected, seen: map[string]string{}, pending: map[OutputKey]dirtyEntry{}}
}

// Observe records the input at now. A first sight or a changed fingerprint marks the affected outputs dirty and
// returns true; the same fingerprint changes nothing.
func (v *Invalidator) Observe(in InputObs, now time.Time) bool {
	fp := Fingerprint(in)
	id := in.Key + "|" + string(in.Day)
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen[id] == fp {
		return false
	}
	v.seen[id] = fp
	for _, k := range v.affected(in) {
		e := dirtyEntry{last: now, notAfter: in.Day}
		if old, ok := v.pending[k]; ok && old.notAfter > e.notAfter {
			e.notAfter = old.notAfter // the latest input day wins: never release before any of them
		}
		v.pending[k] = e
	}
	return true
}

// Dirty is the number of outputs waiting.
func (v *Invalidator) Dirty() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.pending)
}

// Range is an inclusive run of as-of days.
type Range struct{ From, To contracts.Day }

// Drain removes and returns the outputs that are quiet at now, sorted by day and without duplicates, and the
// range they span (nothing outside it is recomputed). An output is not released before the day of its input.
func (v *Invalidator) Drain(now time.Time) ([]OutputKey, Range) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []OutputKey
	for k, e := range v.pending {
		if now.Sub(e.last) < v.quiet || !inputReached(e.notAfter, now) {
			continue
		}
		out = append(out, k)
		delete(v.pending, k)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Day != out[b].Day {
			return out[a].Day < out[b].Day
		}
		return out[a].Key < out[b].Key
	})
	if len(out) == 0 {
		return nil, Range{}
	}
	return out, Range{From: out[0].Day, To: out[len(out)-1].Day}
}

// inputReached is true when now is not before the start of the input's day (UTC).
func inputReached(day contracts.Day, now time.Time) bool {
	t, err := parseDay(day)
	if err != nil {
		return true
	}
	return !now.Before(t)
}

// ShouldWriteMissing is false while the input of the output has not arrived: a missing row then would stand
// for something that is only late.
func ShouldWriteMissing(inputsComplete bool) bool { return inputsComplete }

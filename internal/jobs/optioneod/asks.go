package optioneod

import (
	"context"
	"errors"
	"sync"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// maxAsks is how often the runs of one key send one contract to the broker: the ask and one more.
const maxAsks = 2

// Asks remembers what the runs of each key asked, so that a run again of a key that was left open asks only the
// contracts without an answer, and none more than maxAsks times. It outlives the job: a job built anew for the same
// day takes it over. It serves the jobs that have an answered_share.
type Asks struct {
	mu   sync.Mutex
	keys map[jobs.CaptureID]*keyAsks
}

// NewAsks is an empty memory.
func NewAsks() *Asks { return &Asks{keys: map[jobs.CaptureID]*keyAsks{}} }

// WithAsks sets the memory of a job built by this package and returns the same job. A nil a returns the job unchanged
// and any other job is an error. Call it once per job, before the first run.
func WithAsks(jb contracts.Job, a *Asks) (contracts.Job, error) {
	j, ok := jb.(*job)
	if !ok {
		return nil, errors.New("optioneod: WithAsks takes a job built by this package")
	}
	if a != nil {
		j.asks = a
	}
	return jb, nil
}

// keyAsks is what was asked of one key of one day. The runs of a key do not overlap, so it has no lock of its own.
type keyAsks struct {
	day     contracts.Day
	capture jobs.CaptureID
	// ended says the key was judged for good: a later run asks all of it anew.
	ended bool
	sent  map[int64]int    // by con_id
	last  map[int64]answer // the stored answer of the contracts, by con_id
	// stored are the rows of the capture of the day, by instrument id; nil until read. A process that did not ask the
	// key yet takes over from them.
	stored map[int]contracts.OptionEod
	read   bool
}

// of is the memory of the key with capture on day. The memory of other days is dropped.
func (a *Asks) of(day contracts.Day, capture jobs.CaptureID) *keyAsks {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, k := range a.keys {
		if k.day != day {
			delete(a.keys, id)
		}
	}
	old, seen := a.keys[capture]
	if seen && !old.ended {
		return old
	}
	// A key that ended is not taken over from the store either: it is asked as if it were new.
	k := &keyAsks{day: day, capture: capture, read: seen, sent: map[int64]int{}, last: map[int64]answer{}}
	a.keys[capture] = k
	return k
}

// memoryOf is the memory of the key with capture, nil for a run that asks all: no memory set, no share rule, or an
// early run, whose capture is its own.
func (r *runState) memoryOf(capture jobs.CaptureID) *keyAsks {
	if r.j.asks == nil || r.j.m.AnsweredShare == 0 || r.slot != r.j.m.Slot {
		return nil
	}
	return r.j.asks.of(r.day, capture)
}

// judged ends the key when its share is reached or nothing is left that may be sent.
func (k *keyAsks) judged(a *answers, share float64) {
	if k != nil && (!a.under(share) || !a.notAsked) {
		k.ended = true
	}
}

// takeOver notes what the stored row of the instrument says of a contract this process did not ask.
func (r *runState) takeOver(ctx context.Context, undID, instrument, conID int64) {
	k := r.kept
	if !k.read {
		k.read = true
		k.stored = r.storedRows(ctx, undID)
	}
	row, ok := k.stored[int(instrument)]
	if !ok || k.sent[conID] > 0 {
		return
	}
	k.sent[conID] = 1
	k.last[conID] = answer{quote: quoteOf(row), row: row, answered: answeredRow(row)}
}

// storedRows are the rows of the key's capture, by instrument id; none when they cannot be read.
func (r *runState) storedRows(ctx context.Context, undID int64) map[int]contracts.OptionEod {
	if r.j.history == nil {
		return nil
	}
	rows, err := r.j.history.OptionEod(ctx, undID, r.day, r.day)
	if err != nil {
		r.j.log().Warn("optioneod: stored rows not read, their contracts are asked again", "job", r.j.m.ID, "err", err.Error())
		return nil
	}
	out := map[int]contracts.OptionEod{}
	for _, row := range rows {
		if row.CaptureID == r.kept.capture.String() {
			out[row.InstrumentID] = row
		}
	}
	return out
}

// quoteOf is the fields of a stored row the tally of a key counts.
func quoteOf(r contracts.OptionEod) broker.Quote {
	return broker.Quote{MarketDataType: r.MarketDataType, Bid: r.Bid, Ask: r.Ask, Last: r.Last, Volume: r.Volume,
		OpenInterest: r.OpenInterest, ImpliedVol: r.IvDecimal, Delta: r.Delta, Gamma: r.Gamma,
		Theta: r.ThetaPerCalendarDay, Vega: r.VegaPerVolPoint}
}

// toAsk drops from a chunk the contracts that have an answer or were sent maxAsks times, and puts what is known of
// them into the answers of the key.
func (r *runState) toAsk(ctx context.Context, undID int64, ids []int64, cs []broker.Contract, tl *tally,
) ([]int64, []broker.Contract) {
	if r.kept == nil {
		return ids, cs
	}
	var keptIDs []int64
	var out []broker.Contract
	for i, c := range cs {
		r.takeOver(ctx, undID, ids[i], c.ConID)
		x, known := r.kept.last[c.ConID]
		if known {
			tl.answers.last[c.ConID] = x
		}
		if (known && x.answered) || r.kept.sent[c.ConID] >= maxAsks {
			continue
		}
		keptIDs, out = append(keptIDs, ids[i]), append(out, c)
	}
	return keptIDs, out
}

// send notes that the contracts go to the broker.
func (k *keyAsks) send(cs []broker.Contract) {
	if k == nil {
		return
	}
	for _, c := range cs {
		k.sent[c.ConID]++
	}
}

// keep notes the stored answer of a contract.
func (k *keyAsks) keep(conID int64, x answer) {
	if k != nil {
		k.last[conID] = x
	}
}

// left reports whether a contract of listed has no answer and may still be sent.
func (k *keyAsks) left(listed []broker.Contract, a *answers) bool {
	for _, c := range listed {
		if !a.last[c.ConID].answered && !a.refused[c.ConID] && k.sent[c.ConID] < maxAsks {
			return true
		}
	}
	return false
}

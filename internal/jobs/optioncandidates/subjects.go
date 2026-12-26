package optioncandidates

import (
	"context"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// A run may be for some stocks of the day alone (the work ledger computes again only what an input changed). Readers
// take the newest run of a day, so such a run also writes the other stocks' rows of that run, as they were.

// The open pulls the job reads, as the ledger names them.
const (
	openDataset   = "obs.option_open"
	openDatasetJP = "obs.option_open.jp"
)

// Inputs are what the key of a stock reads that can settle during the day: the open pull of that stock.
func (j *job) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	return j.inputsOf(key, openDataset)
}

// Inputs of a JP stock is its open pull.
func (j *jpJob) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	return j.inputsOf(key, openDatasetJP)
}

func (j *job) inputsOf(key contracts.ExpectedKey, dataset string) []contracts.ExpectedKey {
	var out []contracts.ExpectedKey
	for _, e := range j.entries {
		if e.Issuer == key.SubjectKey {
			out = append(out, contracts.ExpectedKey{DatasetID: dataset, SubjectKey: e.Contract.Symbol})
		}
	}
	return out
}

// previousRows reads the rows of the newest run of a day; nil when the store cannot, and then every run is whole.
func (j *job) previousRows() candidatecur.Reader {
	w := j.st.Candidates
	if s, ok := w.(settingsRows); ok {
		w = s.inner
	}
	r, _ := w.(candidatecur.Reader)
	return r
}

// narrow returns the entries of the stocks keys name, and whether that leaves some of es out. Without keys, or when
// the previous rows cannot be read, the run is for all.
func (j *job) narrow(es []jobs.WatchEntry, keys []contracts.ExpectedKey) ([]jobs.WatchEntry, bool) {
	if len(keys) == 0 || j.previousRows() == nil {
		return es, false
	}
	out := slices.DeleteFunc(slices.Clone(es), func(e jobs.WatchEntry) bool {
		return !slices.ContainsFunc(keys, func(k contracts.ExpectedKey) bool { return k.SubjectKey == e.Issuer })
	})
	return out, len(out) < len(es)
}

// carried are the rows of the newest run of day of the stocks of all that are not in computed, stamped at at.
func (j *job) carried(ctx context.Context, day contracts.Day, all, computed []jobs.WatchEntry, at time.Time,
	kinds ...compute.CandidateKind,
) ([]store.Candidate, error) {
	var out []store.Candidate
	other := func(es []jobs.WatchEntry, issuer string) bool {
		return slices.ContainsFunc(es, func(e jobs.WatchEntry) bool { return e.Issuer == issuer })
	}
	for _, kind := range kinds {
		rows, err := j.previousRows().CandidatesIn(ctx, day, string(kind), j.m.Source.Currency)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if other(all, r.Issuer) && !other(computed, r.Issuer) {
				r.ComputedAt = at
				out = append(out, r.Candidate)
			}
		}
	}
	return out, nil
}

// slotTaken reports that a whole run wrote nothing because another run holds its slot.
func (j *job) slotTaken(written int, partial bool, rows []store.Candidate) bool {
	return written == 0 && !partial && j.slotWriter() && len(rows) > 0
}

// withCarried adds to the rows of a run for some stocks the carried rows of the others; a whole run is as it is.
func (j *job) withCarried(ctx context.Context, rows []store.Candidate, partial bool, day contracts.Day,
	all, computed []jobs.WatchEntry, at time.Time, kinds ...compute.CandidateKind,
) ([]store.Candidate, error) {
	if !partial {
		return rows, nil
	}
	kept, err := j.carried(ctx, day, all, computed, at, kinds...)
	return append(rows, kept...), err
}

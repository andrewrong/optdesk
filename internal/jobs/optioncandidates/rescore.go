package optioncandidates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optioncandapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// Rescore screens the watched US names in symbols anew, with the rule, the job.toml params and the owner's overrides
// of the job, on the stores as they are now, and returns the rows of the whole run as the Recomputer of the job would
// write them: the rows of the screened names, then those of prev for every other name, ranked over the run. Nothing is
// written. The page of one stock calls it with st.Open set to the reader that puts the refreshed quotes over the
// stored ones and with at, the instant the refresh finished, which becomes RunAt.
func Rescore(ctx context.Context, st CandidateStores, rule compute.OptionCandidates, entries []jobs.WatchEntry,
	at time.Time, day contracts.Day, symbols []string, prev PreviousFunc) ([]store.Candidate, error) {
	w := &collectWriter{}
	st.Candidates, st.Strategy, st.Results = w, nil, nil
	jb, err := New(st, rule, entries, fixedAt(at))
	if err != nil {
		return nil, fmt.Errorf("rescore: %w", err)
	}
	return rescoreRun(ctx, jb, w, day, symbols, prev)
}

// RescoreJP is Rescore for the yen job.
func RescoreJP(ctx context.Context, st CandidateStores, rule optioncandapi.CurrencyRule, entries []jobs.WatchEntry,
	at time.Time, day contracts.Day, symbols []string, prev PreviousFunc) ([]store.Candidate, error) {
	w := &collectWriter{}
	st.Candidates, st.Strategy, st.Results = w, nil, nil
	jb, err := NewJP(JPStores{CandidateStores: st, Rows: w}, rule, entries, fixedAt(at))
	if err != nil {
		return nil, fmt.Errorf("rescore jp: %w", err)
	}
	return rescoreRun(ctx, jb, w, day, symbols, prev)
}

func rescoreRun(ctx context.Context, jb contracts.Job, w *collectWriter, day contracts.Day, symbols []string, prev PreviousFunc) ([]store.Candidate, error) {
	rc, ok := jb.(Recomputer)
	if !ok {
		return nil, errors.New("rescore: the job cannot recompute")
	}
	if res := rc.Recompute(ctx, day, symbols, prev); res.Err != nil {
		return nil, fmt.Errorf("rescore: %w", res.Err)
	}
	return w.rows, nil
}

// collectWriter keeps the rows of the one write of a recompute in memory.
type collectWriter struct{ rows []store.Candidate }

var (
	_ store.CandidateWriter = (*collectWriter)(nil)
	_ candidatecur.Writer   = (*collectWriter)(nil)
)

func (c *collectWriter) InsertCandidates(_ context.Context, rows []store.Candidate) (int, error) {
	c.rows = append([]store.Candidate(nil), rows...)
	return len(rows), nil
}

func (c *collectWriter) InsertCandidatesIn(_ context.Context, rows []candidatecur.Row) (int, error) {
	c.rows = make([]store.Candidate, len(rows))
	for i, r := range rows {
		c.rows[i] = r.Candidate
	}
	return len(rows), nil
}

// fixedAt is a clock that always answers one instant.
type fixedAt time.Time

func (f fixedAt) Now() time.Time { return time.Time(f) }

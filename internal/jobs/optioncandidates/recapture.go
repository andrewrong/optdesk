package optioncandidates

import (
	"context"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// PreviousFunc reads the rows of the newest run of a day, of every kind of the job and in the currency of the job.
type PreviousFunc = func(ctx context.Context, day contracts.Day) ([]store.Candidate, error)

// Recomputer is the candidate recompute that follows a manual re-capture. Recompute screens the watched names in
// fresh (their symbols) anew on the stored quotes, the way Run does, and publishes one complete run: the rows of
// every other name are those of the newest run, as they were (status, reasons, values, quote time), and Rank is set
// again over the whole run. Candidate readers take only the newest run of a day, so the run must be complete.
// A name whose re-capture returned nothing usable is left out of fresh and keeps its rows. When the screening gives
// no row at all nothing is written and the rows of the newest run stay.
type Recomputer interface {
	Recompute(ctx context.Context, day contracts.Day, fresh []string, prev PreviousFunc) contracts.JobResult
}

var (
	_ Recomputer = (*job)(nil)
	_ Recomputer = (*callsJob)(nil)
	_ Recomputer = (*jpJob)(nil)
)

// Recompute is the re-capture recompute of the US job (see Recomputer).
func (j *job) Recompute(ctx context.Context, day contracts.Day, fresh []string, prev PreviousFunc) contracts.JobResult {
	sc := j.scoped(fresh, prev, j.st.Candidates, nil)
	return sc.Run(ctx, day, nil)
}

// Recompute is the re-capture recompute of the job with the call rows.
func (j *callsJob) Recompute(ctx context.Context, day contracts.Day, fresh []string, prev PreviousFunc) contracts.JobResult {
	sc := &callsJob{job: j.scoped(fresh, prev, j.st.Candidates, nil), div: j.div}
	return sc.Run(ctx, day, nil)
}

// Recompute is the re-capture recompute of the JP job.
func (j *jpJob) Recompute(ctx context.Context, day contracts.Day, fresh []string, prev PreviousFunc) contracts.JobResult {
	mw := &mergeWriter{prev: prev, currency: j.m.Source.Currency, cur: j.rows}
	sc := &jpJob{job: j.scoped(fresh, prev, nil, mw), rule: j.rule, rows: mw, after: j.after}
	mw.fresh = issuersOf(sc.entries)
	return sc.Run(ctx, day, nil)
}

// scoped is a copy of the job that watches only the entries whose symbol is in fresh and writes through a
// mergeWriter. With a ready mw (the JP job) its inner writer is already set.
func (j *job) scoped(fresh []string, prev PreviousFunc, inner store.CandidateWriter, mw *mergeWriter) *job {
	var entries []jobs.WatchEntry
	for _, e := range j.entries {
		if slices.Contains(fresh, e.Contract.Symbol) {
			entries = append(entries, e)
		}
	}
	if mw == nil {
		mw = &mergeWriter{prev: prev, currency: j.m.Source.Currency, inner: inner}
		mw.cur, _ = inner.(candidatecur.Writer)
	}
	mw.fresh = issuersOf(entries)
	st := j.st
	st.Candidates = mw
	return &job{m: j.m, slot: j.slot, params: j.params, scope: j.scope, st: st, rule: j.rule, entries: entries, clk: j.clk}
}

func issuersOf(entries []jobs.WatchEntry) map[string]bool {
	out := make(map[string]bool, len(entries))
	for _, e := range entries {
		out[e.Issuer] = true
	}
	return out
}

// mergeWriter takes the rows of the screened names and writes them with the carried rows of the newest run as one
// run: a new run id on every row, and the rank of the whole run.
type mergeWriter struct {
	prev     PreviousFunc
	fresh    map[string]bool // issuers screened anew
	currency string
	inner    store.CandidateWriter // the plain writer, when cur is nil
	cur      candidatecur.Writer   // the writer with the currency, when the store has one
}

var (
	_ store.CandidateWriter = (*mergeWriter)(nil)
	_ candidatecur.Writer   = (*mergeWriter)(nil)
)

// InsertCandidates merges the rows into the newest run and writes the run.
func (m *mergeWriter) InsertCandidates(ctx context.Context, rows []store.Candidate) (int, error) {
	return m.write(ctx, rows, m.currency)
}

// InsertCandidatesIn is InsertCandidates for the rows with a currency.
func (m *mergeWriter) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	plain := make([]store.Candidate, len(rows))
	currency := m.currency
	for i, r := range rows {
		plain[i], currency = r.Candidate, r.Currency
	}
	return m.write(ctx, plain, currency)
}

func (m *mergeWriter) write(ctx context.Context, rows []store.Candidate, currency string) (int, error) {
	if len(rows) == 0 {
		return 0, nil // nothing screened anew: the newest run stays
	}
	day := rows[0].SessionDay
	prev, err := m.prev(ctx, day)
	if err != nil {
		return 0, fmt.Errorf("read the newest run: %w", err)
	}
	all := slices.Clone(rows)
	for _, r := range prev {
		if !m.fresh[r.Issuer] {
			all = append(all, r)
		}
	}
	if err := rankKinds(all); err != nil {
		return 0, err
	}
	setRunID(day, all)
	if m.cur == nil {
		return m.inner.InsertCandidates(ctx, all)
	}
	out := make([]candidatecur.Row, len(all))
	for i, r := range all {
		out[i] = candidatecur.Row{Candidate: r, Currency: currency}
	}
	return m.cur.InsertCandidatesIn(ctx, out)
}

// rankKinds sets Rank of the short put rows and of the covered call rows, each kind over the whole run; a guard row
// has no rank.
func rankKinds(rows []store.Candidate) error {
	for _, kind := range []compute.CandidateKind{compute.KindShortPut, compute.KindCoveredCall} {
		var idx []int
		var part []store.Candidate
		for i, r := range rows {
			if compute.CandidateKind(r.Kind) == kind {
				idx, part = append(idx, i), append(part, r)
			}
		}
		if err := rankRun(part); err != nil {
			return fmt.Errorf("rank %s rows: %w", kind, err)
		}
		for k, i := range idx {
			rows[i] = part[k]
		}
	}
	return nil
}

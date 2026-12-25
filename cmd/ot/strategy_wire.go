package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidate"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/andrewrong/optdesk/internal/store/strategyresultpg"
	"github.com/andrewrong/optdesk/internal/strategy"
	"github.com/andrewrong/optdesk/internal/strategy/shortput"
)

// The management defaults of the short put (docs/design/strategy-framework.md, Decision 9): hold to expiry; the
// early-close numbers are what the replay of step 2 compares.
const (
	shortPutCloseMode = shortput.CloseExpiry
	shortPutEarlyKeep = "0.50"
	shortPutEarlyDTE  = "21"
)

// resultStore is the results store as the job writes it and the command reads it: the store and its close.
type resultStore = strategyresult.Store

// openStrategyResultsFunc opens strategy.result with one DSN line (internal/store/strategyresultpg.Open).
type openStrategyResultsFunc func(ctx context.Context, dsn string) (resultStore, error)

// openStrategyResults opens the results store; a failed open is a nil interface, not a typed nil.
func openStrategyResults(ctx context.Context, dsn string) (resultStore, error) {
	s, err := strategyresultpg.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// shadowStores is what option_candidates gets for the shadow of the strategies; both nil is the job of today.
type shadowStores struct {
	strategy strategy.Strategy
	results  resultStore
}

// buildStrategies is the one place the list of strategies is built: today the short put, over the put rule, the
// [params] of the manifest of option_candidates and the management defaults. An error of optioncandidates.Params
// is returned as it is; the limits are never copied here.
func buildStrategies(rule compute.OptionCandidates) ([]strategy.Strategy, error) {
	p, err := optioncandidates.Params()
	if err != nil {
		return nil, err
	}
	sp, err := shortput.New(rule, p, shortput.Values{CloseMode: shortPutCloseMode, EarlyKeep: shortPutEarlyKeep, EarlyDTE: shortPutEarlyDTE})
	if err != nil {
		return nil, err
	}
	return []strategy.Strategy{sp}, nil
}

// shadowOf opens the results store with the candidate line and builds the short put for the shadow. The open
// error names the key and never a value. A deps without the opener gives no shadow.
func (f jobFactory) shadowOf(ctx context.Context, dsn string, extra *closerSet) (shadowStores, error) {
	if f.d.openStrategyResults == nil || f.d.newCandidateRule == nil {
		return shadowStores{}, nil
	}
	res, err := f.d.openStrategyResults(ctx, dsn)
	if err != nil {
		return shadowStores{}, causefDSN(err, dsn, "open strategy results with %s failed", store.DSNEnvCandidate)
	}
	extra.addCloser(res)
	list, err := buildStrategies(f.d.newCandidateRule())
	if err != nil {
		return shadowStores{}, fmt.Errorf("build strategies failed: %w", err)
	}
	if len(list) != 1 {
		return shadowStores{}, errors.New("build strategies failed: the job takes one strategy")
	}
	return shadowStores{strategy: list[0], results: res}, nil
}

// openOldCandidateStore opens the old candidate store (candidates.option_candidate); a failed open is a nil
// interface, not a typed nil. strategy-compare reads its old side through it, so it does not follow the cutover.
func openOldCandidateStore(ctx context.Context, dsn string) (candidateStore, error) {
	s, err := candidate.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// resultCandidates is the candidate store of the cutover: the result reader over the old one, and the close of both.
type resultCandidates struct {
	store.CandidateReader
	res    resultStore
	old    candidateStore
	ranged candidaterange.Reader
}

// companyCandidateReader reads the candidate rows of some underlyings of one day and currency from the old rows;
// ran says whether the day has a run at all, which a range read cannot tell (candidate.Store).
type companyCandidateReader interface {
	CompanyCandidates(ctx context.Context, day contracts.Day, kind, currency string,
		underlyings []int) ([]store.Candidate, bool, error)
}

// The production old store has the company read, or the company page would have no candidates.
var _ companyCandidateReader = (*candidate.Store)(nil)

// CompanyRuns is the company read of the old store, nil when it has none. The job writes the old rows before the
// result rows of a run, so a day has a run when the old rows have one.
func (r resultCandidates) CompanyRuns() companyCandidateReader {
	c, _ := r.old.(companyCandidateReader)
	return c
}

// CandidateRange is the range read of the same rows as Candidates, nil when a store under it has none.
func (r resultCandidates) CandidateRange() candidaterange.Reader { return r.ranged }

// candidateRangeOf is the range reader over both tables; nil when the old store or the result store cannot read by
// underlyings.
func candidateRangeOf(res resultStore, old candidateStore) candidaterange.Reader {
	rr, okRes := res.(candidaterange.ResultReader)
	or, okOld := old.(candidaterange.Reader)
	if !okRes || !okOld {
		return nil
	}
	return strategyresultpg.NewRangeReader(rr, or)
}

func (r resultCandidates) Close() error {
	return errors.Join(r.res.Close(), r.old.Close())
}

// resultCandidatesCur is resultCandidates over an old store that reads rows by currency: it passes CandidatesIn
// through, so the site finds the yen reader on the live path. An old store without it gets resultCandidates alone.
type resultCandidatesCur struct {
	resultCandidates
	cur candidatecur.Reader
}

func (r resultCandidatesCur) CandidatesIn(ctx context.Context, day contracts.Day, kind, currency string) ([]candidatecur.Row, error) {
	return r.cur.CandidatesIn(ctx, day, kind, currency)
}

// openResultCandidateStore is the default of deps.openCandidate (docs/design/strategy-framework.md, 8 cutover):
// short_put of a day with a result run is read from strategy.result, everything else from the old rows. A failed
// open is a nil interface, not a typed nil.
func openResultCandidateStore(ctx context.Context, dsn string) (candidateStore, error) {
	return openResultCandidateWith(openStrategyResults, openOldCandidateStore)(ctx, dsn)
}

// openResultCandidateWith is openResultCandidateStore over the given openers, so a test hands it fake stores.
func openResultCandidateWith(openRes openStrategyResultsFunc, openOld openCandidateFunc) openCandidateFunc {
	return func(ctx context.Context, dsn string) (candidateStore, error) {
		res, err := openRes(ctx, dsn)
		if err != nil {
			return nil, err
		}
		old, err := openOld(ctx, dsn)
		if err != nil {
			_ = res.Close()
			return nil, err
		}
		rc := resultCandidates{CandidateReader: strategyresultpg.NewCandidateReader(res, oldReader(old)), res: res, old: old,
			ranged: candidateRangeOf(res, old)}
		if cur, ok := old.(candidatecur.Reader); ok {
			return resultCandidatesCur{resultCandidates: rc, cur: cur}, nil
		}
		return rc, nil
	}
}

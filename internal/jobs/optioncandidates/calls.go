package optioncandidates

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
)

var _ NewOptionCandidatesCallsFunc = NewWithCalls

// callsJob is the job of New plus a dividend reader: one run writes the short_put, covered_call and
// held_call_guard rows of the same run id. ID, Schedule, RunBound, RestartSensitive, Plan and Skipped are the
// ones of the embedded job.
type callsJob struct {
	*job
	div dividend.Reader
}

// NewWithCalls builds the same job as New and adds the covered-call and held-call-guard rows to its run. A nil
// dividend reader is an error; the other requirements are those of New.
func NewWithCalls(
	st CandidateStores, div dividend.Reader, rule compute.OptionCandidates, entries []jobs.WatchEntry, clk clock.Clock,
) (contracts.Job, error) {
	if div == nil {
		return nil, errors.New("optioncandidates: the dividend reader is required")
	}
	base, err := New(st, rule, entries, clk)
	if err != nil {
		return nil, err
	}
	return &callsJob{job: base.(*job), div: div}, nil
}

// Run reads the stores and the newest dividend row of each watched US underlying and writes the rows of the day
// under a new run id: puts first, then covered calls, then held-call guards. Nothing is written when a read fails.
//

func (j *callsJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	us, _ := j.split()
	if _, partial := j.narrow(us, keys); partial {
		return j.run(ctx, day, keys)
	}
	return j.once(ctx, day, func() contracts.JobResult { return j.run(ctx, day, keys) })
}

//nolint:funlen // the body of Run, unchanged
func (j *callsJob) run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	all, skipped := j.split()
	us, partial := j.narrow(all, keys)
	src := newSourceRun(j.job, day)
	defer func() {
		skipped = append(skipped, src.finish()...)
		j.mu.Lock()
		j.skipped = skipped
		j.mu.Unlock()
	}()
	days, windows, err := sessionDays(ctx, j.st.SessionDays, j.slot.calendar, day)
	if err != nil {
		return fail("read_session_days_failed", err)
	}
	ulist, missing, err := j.locate(ctx, day, us)
	if err != nil {
		return fail("read_chain_catalog_failed", err)
	}
	for _, s := range missing {
		skipped = append(skipped, "US entry "+s+": no chain day of option_eod, no row")
	}
	src.nNone = len(missing)
	src.begin(ctx, days, windows)
	rate, rateDay, err := j.rate(ctx, day)
	if err != nil {
		return fail("read_rate_failed", err)
	}
	rc := runCtx{day: day, days: days, rate: rate, rateDay: rateDay, now: j.clk.Now().UTC()}
	rc.params = j.runParams(ctx, rc.now)
	src.params = rc.params
	rc.skipped = &skipped
	var puts, calls, guards []store.Candidate
	shadow := newShadow(j.st)
	for _, ul := range ulist {
		rows, failed := j.underlying(ctx, rc, src, entryOf(us, ul.issuer), ul, shadow)
		if failed != nil {
			return *failed
		}
		for _, row := range rows {
			switch compute.CandidateKind(row.Kind) {
			case compute.KindShortPut:
				puts = append(puts, row)
			case compute.KindCoveredCall:
				calls = append(calls, row)
			case compute.KindHeldCallGuard:
				guards = append(guards, row)
			}
		}
	}
	// Ranks are per kind; a guard row has no yield and no rank.
	rows, err := j.withCarried(ctx, append(append(puts, calls...), guards...), partial, day, all, us, rc.now,
		compute.KindShortPut, compute.KindCoveredCall, compute.KindHeldCallGuard)
	if err != nil {
		return fail("read_previous_rows_failed", err)
	}
	if rows, err = rankByKind(rows); err != nil {
		return fail("rank_candidates_failed", err)
	}
	setRunID(day, rows)
	if _, err := j.insertRows(ctx, rows, partial); err != nil {
		return fail("write_candidates_failed", err)
	}
	shadow.write(ctx, rows)
	res := contracts.JobResult{Returned: len(rows)}
	for _, r := range rows {
		if r.Status == "ok" {
			res.Usable++
		}
	}
	return res
}

// runCtx is what one run reads once and every underlying shares.
type runCtx struct {
	day     contracts.Day
	days    []contracts.Day
	rate    string
	rateDay contracts.Day
	now     time.Time
	params  compute.CandidateParams
	skipped *[]string // the run's Skipped lines; a held call with no quote of the same terms is counted here
}

// underlying reads the stores of one underlying, evaluates the three kinds and maps the rows; a failure is the
// result the run returns.
func (j *callsJob) underlying(
	ctx context.Context, rc runCtx, src *sourceRun, entry jobs.WatchEntry, ul underlyingRef, shadow *shadowRun,
) ([]store.Candidate, *contracts.JobResult) {
	failWith := func(code string, err error) ([]store.Candidate, *contracts.JobResult) {
		res := fail(code, err)
		return nil, &res
	}
	ch, err := src.chain(ctx, ul, entry, true)
	if err != nil {
		return failWith("read_chain_failed", err)
	}
	ul.chainDay = ch.chainDay
	spot, quotes := ch.spot, ch.quotes
	info, ev, err := j.earnings(ctx, entry, ul.chainDay)
	if err != nil {
		return failWith("read_earnings_failed", err)
	}
	accts, err := j.accounts(ctx, ul.symbol, rc.days)
	if err != nil {
		return failWith("read_account_failed", err)
	}
	terms, err := j.heldShortCalls(ctx, ul.symbol, rc.days)
	if err != nil {
		return failWith("read_account_failed", err)
	}
	held, unmatched := matchHeld(terms, quotes)
	if unmatched > 0 && rc.skipped != nil {
		*rc.skipped = append(*rc.skipped, fmt.Sprintf("%s: %d held short call(s) with no quote of the same terms, no guard row", ul.symbol, unmatched))
	}
	div, err := j.dividendOf(ctx, ul, rc.day)
	if err != nil {
		return failWith("read_dividend_failed", err)
	}
	inputs := []contracts.Day{ul.chainDay}
	if info != nil {
		inputs = append(inputs, info.RowDay)
	}
	if div != nil {
		inputs = append(inputs, div.RowDay)
	}
	for _, a := range accts {
		inputs = append(inputs, a.CaptureDay)
	}
	in := compute.CandidateInput{
		RunDay: rc.day, RunAt: rc.now, ChainDay: ul.chainDay, SessionDays: trimSessionDays(rc.days, inputs...), Underlying: ul.symbol,
		Spot: spot, Quotes: quotes, BuyPrice: entry.BuyPrice, SalePrice: entry.SalePrice, Earnings: info,
		Dividend: div, Rate: rc.rate, RateDay: rc.rateDay, Accounts: accts, OpenShortIDs: held,
		Kinds: []compute.CandidateKind{compute.KindShortPut, compute.KindCoveredCall, compute.KindHeldCallGuard},
	}
	shadow.add(in, ul, ev)
	var rows []store.Candidate
	for _, c := range j.rule.Evaluate(in, rc.params) {
		ch.addMarks(&c)
		addBuySourceMark(&c, entry)
		row, err := toStoreRow(c, rc.day, ul, ev, rc.now)
		if err != nil {
			return failWith("map_candidate_failed", err)
		}
		if div != nil && div.State == "present" && c.Kind != compute.KindShortPut {
			if div.NextExDate != "" {
				d := div.NextExDate
				row.NextExDate = &d
			}
			row.ExAmount = optPtr(div.Amount)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// dividendOf reads the dividend rows of the look-back window and answers the newest as the rule's input; no row
// gives nil. Only a present row carries the date and the amount.
func (j *callsJob) dividendOf(ctx context.Context, ul underlyingRef, day contracts.Day) (*compute.DividendInfo, error) {
	rows, err := j.div.Dividends(ctx, int(ul.id), addDays(day, -lookbackDays), day)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	last := rows[len(rows)-1]
	info := &compute.DividendInfo{State: string(last.Status), RowDay: contracts.Day(last.SessionDay.Format(time.DateOnly))}
	if info.State == "present" {
		if last.NextExDate != nil {
			info.NextExDate = contracts.Day(last.NextExDate.Format(time.DateOnly))
		}
		if last.NextAmount != nil {
			info.Amount = *last.NextAmount
		}
	}
	return info, nil
}

// heldTerms are the contract terms of a held short call; the account's con_id is not an instrument id.
type heldTerms struct {
	expiry string
	strike *big.Rat
}

// matchHeld finds the instrument id of the call quote with the same expiry and strike of each held call, sorted and
// without duplicates; it also counts the held calls no quote matches.
func matchHeld(terms []heldTerms, quotes []compute.OptionQuote) ([]string, int) {
	seen := map[string]bool{}
	unmatched := 0
	for _, h := range terms {
		found := false
		for _, q := range quotes {
			k, ok := new(big.Rat).SetString(strings.TrimSpace(q.Strike))
			if q.Right == "C" && string(q.Expiry) == h.expiry && ok && k.Cmp(h.strike) == 0 {
				seen[q.InstrumentID] = true
				found = true
			}
		}
		if !found {
			unmatched++
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, unmatched
}

// heldShortCalls lists the terms of the short calls on symbol in the newest capture of each alias, without
// duplicates. A nil account reader gives none.
func (j *job) heldShortCalls(ctx context.Context, symbol string, days []contracts.Day) ([]heldTerms, error) {
	if j.st.Accounts == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	var out []heldTerms
	for _, alias := range j.st.Aliases {
		for tries, i := 0, len(days)-1; i >= 0 && tries < captureLookup; tries, i = tries+1, i-1 {
			values, err := j.st.Accounts.Values(ctx, alias, string(days[i]))
			if err != nil {
				return nil, err
			}
			if len(values) == 0 {
				continue
			}
			positions, err := j.st.Accounts.Positions(ctx, alias, string(days[i]))
			if err != nil {
				return nil, err
			}
			for _, p := range positions {
				strike, ok := new(big.Rat).SetString(strings.TrimSpace(p.Strike))
				key := p.Expiry + "|" + p.Strike
				if !isShortCall(p, symbol) || !ok || seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, heldTerms{expiry: p.Expiry, strike: strike})
			}
			break
		}
	}
	return out, nil
}

func isShortCall(p store.Position, symbol string) bool {
	q, ok := new(big.Rat).SetString(strings.TrimSpace(p.Quantity))
	return ok && q.Sign() < 0 && strings.EqualFold(p.Symbol, symbol) && p.SecType == "option" && p.Right == "call"
}

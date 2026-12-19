package optioncandidates

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// Statuses of an obs.option_open row that the source reads (docs/design/candidates-at-open.md Decision 1).
const (
	openStatusOK        = 1
	openStatusPartial   = 2
	openStatusNoData    = 3
	openStatusNotListed = 4
	openStatusDeferred  = 7

	// noQuoteCode is the error code of a status 3 row the broker answered with no bid and no ask (optionopen).
	noQuoteCode = "NO_QUOTE"

	markEodFallback    = "eod_fallback"
	markOIPriorSession = "oi_prior_session"
)

// sourceParams are the values of the [source] table of job.toml.
type sourceParams struct {
	OpenMinRatio       float64 `toml:"open_min_ratio"`
	NeedHigh           string  `toml:"need_high"`
	OILookbackSessions int     `toml:"oi_lookback_sessions"`
	// Currency is the currency of the open rows the job reads ("USD" in job.toml, "JPY" in job_jp.toml).
	Currency string `toml:"currency"`
	// EodFallback says whether a name with no usable open chain takes the option_eod chain (true in job.toml).
	EodFallback bool `toml:"eod_fallback"`
}

// chainResult is the chain of one underlying as the run reads it: one source and one chain day for both rights.
type chainResult struct {
	chainDay contracts.Day
	spot     string
	quotes   []compute.OptionQuote
	fallback bool            // the eod path of a run that holds an open reader
	oiPrior  map[string]bool // instrument ids whose open interest came from an earlier eod session
	unusable bool            // a job without eod fallback found no usable open chain; quotes are what the open held
	earlier  bool            // the chain is from an earlier session than the run day
	fromOpen bool            // the chain is the open rows
	spotMark string          // "spot_open:<day>", "spot_chain" or "no_spot"
}

// addMarks appends the marks the source owes to the row.
func (r chainResult) addMarks(c *compute.Candidate) {
	if r.fallback {
		c.Marks = append(c.Marks, markEodFallback)
	}
	if r.earlier {
		c.Marks = append(c.Marks, markChainDayPrefix+string(r.chainDay))
	}
	if r.spotMark != "" {
		c.Marks = append(c.Marks, r.spotMark)
	}
	if r.spotMark == markNoSpot {
		blockNoSpot(c)
	}
	if c.Right == "P" && r.oiPrior[c.InstrumentID] {
		c.Marks = append(c.Marks, markOIPriorSession)
	}
}

// blockNoSpot blocks a row that has no spot: status blocked, its quote gate blocked no_spot, no rank.
func blockNoSpot(c *compute.Candidate) {
	c.Status, c.Rank, c.RankInUnderlying = "blocked", 0, 0
	for i := range c.Gates {
		if c.Gates[i].Gate == "quote" && c.Gates[i].Status != compute.GateBlock {
			c.Gates[i] = compute.GateResult{Gate: "quote", Status: compute.GateBlock, Reason: markNoSpot}
		}
	}
}

// sourceRun is the source of one Run: the open snapshot of the day, read once, and the counts of the run.
type sourceRun struct {
	j       *job
	params  compute.CandidateParams // the params of the run: the window of the owner or of job.toml
	day     contracts.Day
	days    []contracts.Day
	begun   bool
	openErr error // the error of the open read, kept for a job that has no fallback to run on
	quiet   bool  // the read succeeded and the day has no open row: the job of today, no mark and no line
	open    map[int][]openRow
	ends    map[string]time.Time // end of each capture (day and slot): the latest received_at of its rows
	latest  string               // key of the capture that ended last
	windows map[contracts.Day]sessionWindow
	excl    exclusionSet
	exclErr error // the read of the exclusions failed: no chain is read, so no wrong capture slips in
	nOpen   int
	nEod    int
	nNone   int
	noTerm  int
	noQuote int
	noCcy   int      // open rows with an empty currency: never read as the currency of the job
	puts    []string // "SYMBOL=n": usable puts at or below need_high times the buy price, per underlying on the open
	lines   []string // Skipped lines of the underlyings that fell back
}

type openRow = contracts.OptionOpen

func newSourceRun(j *job, day contracts.Day) *sourceRun {
	return &sourceRun{j: j, day: day, params: j.params}
}

func (j *job) logger() *slog.Logger {
	if j.st.log != nil {
		return j.st.log
	}
	return slog.Default()
}

// captureKey names the capture a row came from: a capture is one slot of one session day.
func captureKey(r openRow) string { return r.SessionDay.String() + "/" + r.Slot }

// noteCaptures records when each capture finished and which one finished last. A capture arrives in batches, so its
// end is the latest received_at of any row of it.
func (s *sourceRun) noteCaptures(rows []openRow) {
	s.ends, s.latest = map[string]time.Time{}, ""
	for _, r := range rows {
		k := captureKey(r)
		if r.ReceivedAt.After(s.ends[k]) {
			s.ends[k] = r.ReceivedAt
		}
		if s.latest == "" || s.ends[k].After(s.ends[s.latest]) {
			s.latest = k
		}
	}
}

// begin reads the open rows of the day once. A nil reader reads nothing; a read error is one warning and leaves
// every underlying on the eod path.
func (s *sourceRun) begin(ctx context.Context, days []contracts.Day, windows map[contracts.Day]sessionWindow) {
	s.days, s.begun, s.windows = days, true, windows
	s.excl, s.exclErr = readExclusions(ctx, s.j.st.Exclusions)
	if s.j.st.Open == nil {
		return
	}
	rows, err := s.j.st.Open.OptionOpen(ctx, s.day)
	if err != nil {
		s.j.logger().Warn("option_open read failed, the underlyings take the eod chain where the job has one",
			"component", "jobs", "status", "degraded", "job", s.j.m.ID, "err", err)
		s.openErr = err
		return
	}
	s.quiet = len(rows) == 0
	s.open = map[int][]openRow{}
	s.noteCaptures(rows)
	for _, r := range rows {
		if s.excl.has(r.InstrumentID, openDay(r, s.day)) {
			continue
		}
		if r.Currency == "" {
			s.noCcy++
			continue
		}
		if r.Currency == s.j.m.Source.Currency {
			s.open[r.UnderlyingID] = append(s.open[r.UnderlyingID], r)
		}
	}
}

// finish returns the Skipped lines of the fallbacks and logs the counts of the run (only with an open reader).
func (s *sourceRun) finish() []string {
	if !s.begun || s.j.st.Open == nil {
		return nil
	}
	s.j.logger().Info("option_candidates source", "component", "jobs", "job", s.j.m.ID, "open", s.nOpen,
		"eod_fallback", s.nEod, "none", s.nNone, "open_rows_without_terms", s.noTerm, "no_quote", s.noQuote, "open_rows_empty_currency", s.noCcy,
		"puts_at_need_high", strings.Join(s.puts, ","))
	return s.lines
}

// chain is the one function that gives the chain of an underlying, for puts only or for both rights. Its spot is the
// underlying_price of a capture of the chain itself (the open rows, or the eod rows of the chain day) whose
// underlying_event_ts is in the regular session of that day: spot_open mark for the open, spot_chain for the eod
// chain, no_spot (the rows are then blocked) when none qualifies.
func (s *sourceRun) chain(ctx context.Context, ul underlyingRef, entry jobs.WatchEntry, calls bool) (chainResult, error) {
	if s.exclErr != nil {
		return chainResult{}, fmt.Errorf("read capture exclusions: %w", s.exclErr)
	}
	res, err := s.chainOf(ctx, ul, entry, calls)
	if err != nil {
		return res, err
	}
	if res.unusable {
		return res, nil
	}
	res.earlier = res.chainDay < s.day
	switch {
	case res.spot == "":
		res.spotMark = markNoSpot
	case res.fromOpen:
		res.spotMark = markSpotOpenPrefix + string(s.day)
	default:
		res.spotMark = markSpotChain
	}
	return res, nil
}

// chainOf reads the chain of an underlying from the open or the eod rows.
func (s *sourceRun) chainOf(ctx context.Context, ul underlyingRef, entry jobs.WatchEntry, calls bool) (chainResult, error) {
	if rows := s.open[int(ul.id)]; len(rows) > 0 {
		res, usable, err := s.fromOpen(ctx, ul, calls, rows)
		if err != nil {
			return chainResult{}, err
		}
		if usable {
			s.nOpen++
			res.fromOpen = true
			return res, nil
		}
		if !s.j.m.Source.EodFallback {
			res.unusable = true
			return res, nil
		}
	}
	if !s.j.m.Source.EodFallback {
		return chainResult{chainDay: s.day, unusable: true}, nil
	}
	spot, q, err := s.j.eodQuotes(ctx, ul, calls, s.windows[ul.chainDay], s.excl)
	if err != nil {
		return chainResult{}, err
	}
	res := chainResult{chainDay: ul.chainDay, spot: spot, quotes: q}
	if s.j.st.Open != nil {
		s.nEod++
		res.fallback = !s.quiet
	}
	if res.fallback {
		s.lines = append(s.lines, fmt.Sprintf("US entry %s: option_open not usable, fell back to option_eod chain day %s", ul.symbol, ul.chainDay))
	}
	return res, nil
}

// eodCloseGrace is how long after the close of the chain day an eod capture still counts: the job runs after the close.
const eodCloseGrace = 4 * time.Hour

// eodWindow is the regular session of the chain day extended by the grace after its close; a zero window stays zero.
func eodWindow(w sessionWindow) sessionWindow {
	if w.open.IsZero() {
		return w
	}
	w.close = w.close.Add(eodCloseGrace)
	return w
}

// eodCapture is the price capture of a stored eod row. A row stored before underlying_event_ts was written has none:
// its received_at, the time of the capture, stands in when the price is positive. A row with no positive price has no
// spot.
func eodCapture(r contracts.OptionEod) capture {
	if r.UnderlyingPrice == nil || *r.UnderlyingPrice <= 0 {
		return capture{nil, nil, r.ReceivedAt}
	}
	ts := r.UnderlyingEventTs
	if ts == nil && !r.ReceivedAt.IsZero() {
		t := r.ReceivedAt
		ts = &t
	}
	return capture{r.UnderlyingPrice, ts, r.ReceivedAt}
}

// eodQuotes reads the rows of the chain day of option_eod, the terms of their contracts (in chunks of 500 ids)
// and joins them; calls false keeps the puts only. spot is the underlying price of the chain, empty when no row
// carries one.
func (j *job) eodQuotes(
	ctx context.Context, ul underlyingRef, calls bool, win sessionWindow, excl exclusionSet,
) (spot string, out []compute.OptionQuote, err error) {
	rows, err := j.st.OptionEod.OptionEod(ctx, ul.id, ul.chainDay, ul.chainDay)
	if err != nil {
		return "", nil, err
	}
	// The row of an instrument received last is its newest capture of the day.
	best := map[int]contracts.OptionEod{}
	for _, r := range rows {
		if excl.has(r.InstrumentID, contracts.Day(r.SessionDay.Format(time.DateOnly))) {
			continue
		}
		if old, ok := best[r.InstrumentID]; !ok || eodCaptureNewer(r, old) {
			best[r.InstrumentID] = r
		}
	}
	caps := make([]capture, 0, len(best))
	for _, r := range best {
		caps = append(caps, eodCapture(r))
	}
	spot, _ = spotOf(caps, eodWindow(win))
	ids := make([]int64, 0, len(best))
	for id := range best {
		ids = append(ids, int64(id))
	}
	terms, err := j.termsOf(ctx, ids)
	if err != nil {
		return "", nil, err
	}
	for _, t := range terms {
		if !calls && t.Right != "P" {
			continue
		}
		r := best[int(t.InstrumentID)]
		out = append(out, compute.OptionQuote{
			InstrumentID: strconv.FormatInt(t.InstrumentID, 10), Expiry: t.ExpirationDate, Right: t.Right,
			Strike: t.Strike, Multiplier: t.Multiplier, Bid: optText(r.Bid), Ask: optText(r.Ask),
			BidSize: intOf(r.BidSize), OpenInterest: oiOf(r.OpenInterest), Delta: optText(r.Delta),
			IV: optText(r.IvDecimal), MarketDataType: r.MarketDataType, QuoteOK: r.Status == 1,
		})
	}
	return spot, out, nil
}

// termsOf reads the terms of the ids in chunks of 500, ids ascending.
func (j *job) termsOf(ctx context.Context, ids []int64) ([]store.OptionTerms, error) {
	slices.Sort(ids)
	var out []store.OptionTerms
	for start := 0; start < len(ids); start += termsChunk {
		end := min(start+termsChunk, len(ids))
		terms, err := j.st.Terms.OptionTerms(ctx, ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, terms...)
	}
	return out, nil
}

// fromOpen builds the chain of an underlying from its open rows and says whether it is usable.
func (s *sourceRun) fromOpen(
	ctx context.Context, ul underlyingRef, calls bool, rows []openRow,
) (chainResult, bool, error) {
	res := chainResult{chainDay: s.day}
	byID := map[int]openRow{}
	for _, r := range rows {
		if r.Status == openStatusDeferred || r.Status == openStatusNotListed {
			continue
		}
		if r.Status == openStatusNoData && r.ErrorCode != nil && *r.ErrorCode == noQuoteCode {
			s.noQuote++
			continue
		}
		if old, ok := byID[r.InstrumentID]; ok && !r.ReceivedAt.After(old.ReceivedAt) {
			continue
		}
		byID[r.InstrumentID] = r
	}
	ids := make([]int64, 0, len(byID))
	caps := make([]capture, 0, len(byID))
	for id, r := range byID {
		ids = append(ids, int64(id))
		caps = append(caps, capture{r.UnderlyingPrice, r.UnderlyingEventTs, r.ReceivedAt})
	}
	res.spot, _ = spotOf(caps, s.windows[s.day])
	terms, err := s.j.termsOf(ctx, ids)
	if err != nil {
		return res, false, err
	}
	s.noTerm += len(byID) - len(terms)
	usable, expected := 0, 0
	today, dayOK := parseDay(s.day)
	for _, t := range terms {
		if !calls && t.Right != "P" {
			continue
		}
		r := byID[int(t.InstrumentID)]
		q := openQuote(t, r)
		k := captureKey(r)
		q.CaptureEndAt, q.NotLatestCapture = s.ends[k], k != s.latest && r.Slot != openquote.SlotRefresh
		res.quotes = append(res.quotes, q)
		if t.Right == "P" && s.inWindow(today, dayOK, t.ExpirationDate) {
			expected++
			if countsAsUsable(q) {
				usable++
			}
		}
	}
	if !enoughUsable(usable, expected, s.j.m.Source.OpenMinRatio) {
		return res, false, nil
	}
	s.puts = append(s.puts, ul.symbol+"="+strconv.Itoa(usable))
	if err := s.joinOpenInterest(ctx, ul, &res); err != nil {
		return res, false, err
	}
	return res, true, nil
}

// inWindow is whether an expiry lies within min_dte..max_dte of the day, the same DTE as countPuts; quotes outside it
// stay in the chain but do not count toward open_min_ratio.
func (s *sourceRun) inWindow(day time.Time, dayOK bool, expiry contracts.Day) bool {
	exp, err := time.Parse(time.DateOnly, string(expiry))
	if err != nil || !dayOK {
		return false
	}
	dte := int(exp.Sub(day).Hours() / 24)
	return dte >= s.params.MinDTE && dte <= s.params.MaxDTE
}

// enoughUsable is whether usable of the expected puts reach the ratio; no expected put is never enough. The ceiling
// keeps ratio*expected from missing a whole number by floating point error.
func enoughUsable(usable, expected int, ratio float64) bool {
	return expected > 0 && float64(usable) >= math.Ceil(ratio*float64(expected)-1e-9)
}

// openQuote maps one open row and its terms to the quote of the rule. QuoteOK is status 1, or status 2 with a bid
// and an ask; a partial row has no model values, so its delta and IV are empty text.
func openQuote(t store.OptionTerms, r openRow) compute.OptionQuote {
	q := compute.OptionQuote{
		InstrumentID: strconv.FormatInt(t.InstrumentID, 10), Expiry: t.ExpirationDate, Right: t.Right,
		Strike: t.Strike, Multiplier: t.Multiplier, Bid: optText(r.Bid), Ask: optText(r.Ask),
		BidSize: intOf(r.BidSize), OpenInterest: missingOI, Delta: optText(r.Delta), IV: optText(r.IvDecimal),
		MarketDataType: r.MarketDataType,
		ReceivedAt:     r.ReceivedAt,
	}
	switch r.Status {
	case openStatusOK:
		q.QuoteOK = true
	case openStatusPartial:
		q.QuoteOK = r.Bid != nil && r.Ask != nil
		q.Delta, q.IV = "", ""
	}
	return q
}

// countsAsUsable is a put quote that was captured (QuoteOK) with its contract terms read; every quote reaching it
// has terms. The DTE window and the buy price are screening of the strategy, not of the capture.
func countsAsUsable(q compute.OptionQuote) bool { return q.QuoteOK }

// missingOI is the open interest of a quote that has none; the rule blocks it as no_open_interest (a captured 0 is 0).
const missingOI = -1

// oiOf is the open interest of a row as the rule reads it: missingOI when the row has no value.
func oiOf(v *float64) int {
	if v == nil {
		return missingOI
	}
	return intOf(v)
}

// joinOpenInterest sets the open interest of each contract of the open from the newest option_eod row of the same
// instrument within the last oi_lookback_sessions session days that has a value (0 is a value); a contract with
// none keeps missingOI.
func (s *sourceRun) joinOpenInterest(ctx context.Context, ul underlyingRef, res *chainResult) error {
	from := s.day
	if n := len(s.days); n > 0 {
		from = s.days[max(0, n-s.j.m.Source.OILookbackSessions)]
	}
	rows, err := s.j.st.OptionEod.OptionEod(ctx, ul.id, from, s.day)
	if err != nil {
		return err
	}
	best := map[int]contracts.OptionEod{}
	for _, r := range rows {
		if r.OpenInterest == nil {
			continue
		}
		old, ok := best[r.InstrumentID]
		if !ok || eodNewer(r, old) {
			best[r.InstrumentID] = r
		}
	}
	for i := range res.quotes {
		q := &res.quotes[i]
		id, _ := strconv.Atoi(q.InstrumentID)
		if r, ok := best[id]; ok {
			q.OpenInterest = intOf(r.OpenInterest)
			if res.oiPrior == nil {
				res.oiPrior = map[string]bool{}
			}
			res.oiPrior[q.InstrumentID] = true
		}
	}
	return nil
}

func eodNewer(a, b contracts.OptionEod) bool {
	if !a.SessionDay.Equal(b.SessionDay.Time) {
		return a.SessionDay.After(b.SessionDay.Time)
	}
	return eodCaptureNewer(a, b)
}

// eodCaptureNewer is whether capture a of a contract was received after b. The time decides, never the capture id (a
// hashed uuid); equal times fall back to the generation and the id only so the choice is the same on every read.
func eodCaptureNewer(a, b contracts.OptionEod) bool {
	if !a.ReceivedAt.Equal(b.ReceivedAt) {
		return a.ReceivedAt.After(b.ReceivedAt)
	}
	if a.Generation != b.Generation {
		return a.Generation > b.Generation
	}
	return a.CaptureID >= b.CaptureID
}

// checkCurrency names the key [source] currency when it is not three upper-case letters, never its value.
func checkCurrency(c string) error {
	if len(c) != 3 || strings.ToUpper(c) != c || strings.TrimSpace(c) != c {
		return errors.New("optioncandidates: manifest: source.currency is invalid")
	}
	return nil
}

// exclusionSet maps an instrument id to the first session day of its wrong captures.
type exclusionSet map[int64]contracts.Day

// has is whether the capture of the instrument on the day is marked wrong.
func (e exclusionSet) has(instrument int, day contracts.Day) bool {
	from, ok := e[int64(instrument)]
	return ok && day >= from
}

// readExclusions reads the exclusions once per run; a nil reader excludes nothing. Several rows of one instrument
// keep the earliest day.
func readExclusions(ctx context.Context, rd openquote.CaptureExclusionReader) (exclusionSet, error) {
	if rd == nil {
		return nil, nil
	}
	rows, err := rd.CaptureExclusions(ctx)
	if err != nil {
		return nil, err
	}
	out := exclusionSet{}
	for _, r := range rows {
		if from, ok := out[r.InstrumentID]; !ok || r.FromSessionDay < from {
			out[r.InstrumentID] = r.FromSessionDay
		}
	}
	return out, nil
}

// openDay is the session day of an open row; a row without one is of the run day.
func openDay(r openRow, run contracts.Day) contracts.Day {
	if r.SessionDay.IsZero() {
		return run
	}
	return contracts.Day(r.SessionDay.Format(time.DateOnly))
}

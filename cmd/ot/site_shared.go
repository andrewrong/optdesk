package main

// Shared helpers of the site pages that other files use (readings fallbacks, demo view, companies
// inputs, ledger with reasons). Moved verbatim out of the page files.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/atombender/go-jsonschema/pkg/types"
)

// demoSiteFigures are the five market figures with the value of their one demo reading.
var demoSiteFigures = map[string]string{
	"market.vix_pctile_3y": "0.5", "market.vxn_pctile_3y": "0.5", "market.rvx_pctile_3y": "0.5",
	"market.sp500_vs_200d": "0.031200", "market.vix_term_ratio": "0.950000",
}

// demoSiteMarketReadings is the ReadingFunc of the market route in the demo profile: one fixed ok
// reading of day to, carrying the parameter data_day, for each of the five figures; others have no row.
func demoSiteMarketReadings(_ context.Context, name, subjectKind, subject string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	v, ok := demoSiteFigures[name]
	if !ok || to < from {
		return nil, nil
	}
	d, err := time.Parse(dayLayout, string(to))
	if err != nil {
		return nil, err
	}
	rec := contracts.ReadingRecord{
		Name: name, SubjectKind: subjectKind, Subject: subject,
		Day: types.SerializableDate{Time: d}, Rev: 1, Version: 1,
		State: "ok", Unit: "decimal", Value: &v,
	}
	param, err := json.Marshal([]map[string]any{{"param": "data_day", "value_num": nil, "value_tag": string(to)}})
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(param, &rec.Parameters); err != nil {
		return nil, err
	}
	return []contracts.ReadingRecord{rec}, nil
}

// demoView is the reading-view reader of the demo profile: one synthetic ok reading of the
// requested day range, carrying the parameter data_day, for any figure and subject.
type demoView struct{}

// WinnerReadings returns one reading dated to, with value 0.5 and data_day to; every rule
// holds a unit decimal. An empty range gives no row.
func (demoView) WinnerReadings(_ context.Context, name, subjectKind, subject string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	if to < from {
		return nil, nil
	}
	d, err := time.Parse(dayLayout, string(to))
	if err != nil {
		return nil, err
	}
	v := "0.5"
	rec := contracts.ReadingRecord{
		Name: name, SubjectKind: subjectKind, Subject: subject,
		Day: types.SerializableDate{Time: d}, Rev: 1, Version: 1,
		State: "ok", Unit: "decimal", Value: &v,
	}
	param, err := json.Marshal([]map[string]any{{"param": "data_day", "value_num": nil, "value_tag": string(to)}})
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(param, &rec.Parameters); err != nil {
		return nil, err
	}
	return []contracts.ReadingRecord{rec}, nil
}

func (demoView) Close() error { return nil }

// companiesDemoSubjects are the two fixed rows of the demo profile, each with a hand price.
var companiesDemoSubjects = []shared.Subject{
	{Issuer: "cik:0000000001", Market: "US", Symbol: "DEMOA", HandPrice: "85.5"},
	{Issuer: "cik:0000000002", Market: "US", Symbol: "DEMOB", HandPrice: "42"},
}

// companiesSubjects are the rows of the page: the demo rows with the demo profile, else one per stored underlying
// with an issuer whose status is active, paused or retired (docs/design/underlyings.md Decision 6). No reader gives
// none; a read error is returned.
func companiesSubjects(ctx context.Context, a *app, rd siteReaders) ([]shared.Subject, error) {
	if a.profile.Name == "demo" {
		return companiesDemoSubjects, nil
	}
	if rd.underlying == nil {
		return nil, nil
	}
	rows, err := rd.underlying.Current(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]shared.Subject, 0, len(rows))
	for _, r := range rows {
		switch r.Status {
		case underlying.StatusActive, underlying.StatusPaused, underlying.StatusRetired:
		default:
			continue
		}
		if r.Issuer == "" {
			continue
		}
		out = append(out, shared.Subject{Issuer: r.Issuer, Market: r.Market, Symbol: r.Symbol, HandPrice: r.BuyPrice})
	}
	return out, nil
}

// isZeroQuantity reports whether decimal text q is zero ("0", "0.0", "-0"); text that is not a number is not zero.
func isZeroQuantity(q string) bool {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(q))
	return ok && r.Sign() == 0
}

// quoteLookbackDays is how far before the page day a quote or an option_eod row is looked for.
const quoteLookbackDays = 7

// spotLookbackDays is how far before the page day a daily close is looked for.
const spotLookbackDays = 14

// nameBatch is the most ids one InstrumentNames call takes.
const nameBatch = 500

// symbolIDs finds the instrument id of an underlying symbol: the catalog lists the ids with option_eod rows, the
// name reader names them, the id whose name equals the symbol is kept (a stock before any other type). A symbol
// the catalog does not give is asked of the optional stock reader by name, and its id is used only when exactly
// one row answers. The catalog answer is read once per resolver; a stock answer is kept per symbol.
type symbolIDs struct {
	catalog store.OptionEodCatalog
	names   store.InstrumentNameReader
	stocks  market_state_page.StockIDReader
	once    sync.Once
	ids     map[string]int64
	err     error
	mu      sync.Mutex
	byStock map[string]int64 // 0 is a symbol the stock reader did not give once
}

func (r *symbolIDs) load(ctx context.Context) {
	r.ids = map[string]int64{}
	list, err := r.catalog.OptionEodLatest(ctx, "")
	if err != nil {
		r.err = err
		return
	}
	isStock := map[string]bool{}
	underlying := make([]int64, 0, len(list))
	for _, e := range list {
		underlying = append(underlying, e.UnderlyingID)
	}
	r.err = inBatches(underlying, func(ids []int64) error {
		got, err := r.names.InstrumentNames(ctx, ids)
		for _, n := range got {
			stock := n.Type == "stock"
			if _, seen := r.ids[n.Name]; seen && (isStock[n.Name] || !stock) {
				continue
			}
			r.ids[n.Name], isStock[n.Name] = n.InstrumentID, stock
		}
		return err
	})
}

// inBatches calls fn with consecutive slices of items of at most nameBatch, and stops at the first error.
func inBatches[T any](items []T, fn func([]T) error) error {
	for i := 0; i < len(items); i += nameBatch {
		if err := fn(items[i:min(i+nameBatch, len(items))]); err != nil {
			return err
		}
	}
	return nil
}

// ID returns the instrument id of symbol; ok is false for a symbol with no match.
func (r *symbolIDs) ID(ctx context.Context, symbol string) (id int64, ok bool, err error) {
	r.once.Do(func() { r.load(ctx) })
	if r.err != nil {
		return 0, false, r.err
	}
	if id, ok = r.ids[symbol]; ok || r.stocks == nil {
		return id, ok, nil
	}
	return r.stockID(ctx, symbol)
}

// stockID asks the stock reader for symbol; only exactly one row gives an id.
func (r *symbolIDs) stockID(ctx context.Context, symbol string) (int64, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id, seen := r.byStock[symbol]; seen {
		return id, id != 0, nil
	}
	got, err := r.stocks.StockIDs(ctx, []string{symbol})
	if err != nil {
		return 0, false, err
	}
	var id int64
	if len(got) == 1 {
		id = got[0].InstrumentID
	}
	if r.byStock == nil {
		r.byStock = map[string]int64{}
	}
	r.byStock[symbol] = id
	return id, id != 0, nil
}

func dayBefore(day contracts.Day, n int) (contracts.Day, error) {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return "", err
	}
	return contracts.Day(t.AddDate(0, 0, -n).Format(dayLayout)), nil
}

// spotOf returns the Spot function: the newest daily close (basis trades) in the two weeks up to the day, as the
// decimal text the bar stores, with the session day of that bar. A symbol with no instrument or no bar gives ok
// false, a gap.
func spotOf(res *symbolIDs, bars bar.PriceBarReader) func(context.Context, string, contracts.Day) (shared.Spot, bool, error) {
	return func(ctx context.Context, symbol string, day contracts.Day) (shared.Spot, bool, error) {
		id, ok, err := res.ID(ctx, symbol)
		if err != nil || !ok {
			return shared.Spot{}, false, err
		}
		from, err := dayBefore(day, spotLookbackDays)
		if err != nil {
			return shared.Spot{}, false, err
		}
		rows, err := bars.PriceBars(ctx, id, "trades", from, day)
		if err != nil || len(rows) == 0 {
			return shared.Spot{}, false, err
		}
		last := rows[len(rows)-1]
		return shared.Spot{Price: last.Close, Day: contracts.Day(last.SessionDay.Format(dayLayout))}, true, nil
	}
}

// offersOf returns the Offers function: the strikes of the puts of the latest option_eod session in the week up
// to the day that have not expired, ascending. The option_eod row has no strike; the terms reader gives it.
func offersOf(res *symbolIDs, eod store.OptionEodReader, terms store.OptionTermsReader) func(context.Context, string, contracts.Day) ([]string, error) {
	return func(ctx context.Context, symbol string, day contracts.Day) ([]string, error) {
		id, ok, err := res.ID(ctx, symbol)
		if err != nil || !ok {
			return nil, err
		}
		from, err := dayBefore(day, quoteLookbackDays)
		if err != nil {
			return nil, err
		}
		rows, err := eod.OptionEod(ctx, id, from, day)
		if err != nil {
			return nil, err
		}
		var last string
		for _, r := range rows {
			if d := r.SessionDay.Format(dayLayout); d > last {
				last = d
			}
		}
		seen := map[int64]bool{}
		var optIDs []int64
		for _, r := range rows {
			if r.SessionDay.Format(dayLayout) == last && !seen[int64(r.InstrumentID)] {
				seen[int64(r.InstrumentID)] = true
				optIDs = append(optIDs, int64(r.InstrumentID))
			}
		}
		// A strike stays the text the terms give: it is deduplicated as text and ordered as a decimal.
		have := map[string]*big.Rat{}
		err = inBatches(optIDs, func(ids []int64) error {
			got, err := terms.OptionTerms(ctx, ids)
			for _, t := range got {
				k, ok := new(big.Rat).SetString(t.Strike)
				if t.Right == "P" && ok && string(t.ExpirationDate) > string(day) {
					have[t.Strike] = k
				}
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(have))
		for k := range have {
			out = append(out, k)
		}
		sort.Slice(out, func(i, j int) bool {
			if c := have[out[i]].Cmp(have[out[j]]); c != 0 {
				return c < 0
			}
			return out[i] < out[j]
		})
		return out, nil
	}
}

// openLedgerWithReasons opens the ledger of a wiring and gives it a reason writer when it has none of its own: the
// ledger that ops.Open returns does not write reasons, the run store of the same runner DSN does. It returns the
// ledger to use and a function that closes what it opened. Without an opener (a test) the ledger is as it is.
func openLedgerWithReasons(ctx context.Context, d deps, dsn string) (store.OpsLedger, func(), error) {
	l, err := d.openLedger(ctx, dsn)
	if err != nil {
		return nil, nil, causef(err, "open ledger with %s failed", store.DSNEnvRunner)
	}
	if _, ok := l.(runview.ReasonWriter); ok || d.openRuns == nil {
		return l, func() { _ = l.Close() }, nil
	}
	s, err := d.openRuns(ctx, dsn)
	if err != nil {
		_ = l.Close()
		return nil, nil, openRunsFailed(store.DSNEnvRunner)
	}
	both := reasonLedger{l, s}
	return both, func() { _ = s.Close(); _ = l.Close() }, nil
}

// reasonLedger is the ledger of a wiring with the reason writer of the run store beside it. It forwards CloseRunning, which
// the embedded interface would hide: the scheduler asserts its ledger to store.RunCloser.
type reasonLedger struct {
	store.OpsLedger
	runview.ReasonWriter
}

// CloseRunning calls the inner ledger's when it is a store.RunCloser, else it is an error.
func (r reasonLedger) CloseRunning(ctx context.Context, now time.Time, reason string) (int, error) {
	c, ok := r.OpsLedger.(store.RunCloser)
	if !ok {
		return 0, errors.New("the ledger cannot close running runs")
	}
	return c.CloseRunning(ctx, now, reason)
}

// UnmarkPresent forwards to the inner ledger when it has the method, which the reconciler's repair at start looks for;
// it is an error when it does not.
func (r reasonLedger) UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error {
	u, ok := r.OpsLedger.(presentUnmarker)
	if !ok {
		return errors.New("the ledger cannot unmark present keys")
	}
	return u.UnmarkPresent(ctx, day, key)
}

// presentUnmarker is the method of the ledger that the reconciler's repair at start asserts; every ledger type the
// production wiring builds must have it, or the repair silently does nothing.
type presentUnmarker interface {
	UnmarkPresent(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error
}

var (
	_ presentUnmarker = reasonLedger{}
	_ presentUnmarker = presenceLedgerCloser{}
)

func openRunsFailed(line string) error { return fmt.Errorf("open run store with %s failed", line) }

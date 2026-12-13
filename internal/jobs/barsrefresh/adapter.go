package barsrefresh

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
)

// WithAdapters replaces the adapters the job fetches through: ibkr for the keys with no yfinance route (and the
// IB steps), yf for the keys with one. A nil adapter is left as built. It reports false for a job New did not build.
func WithAdapters(j contracts.Job, ibkr, yf sources.Adapter) bool {
	jb, ok := j.(*job)
	if !ok {
		return false
	}
	if ibkr != nil {
		jb.ibkr = ibkr
	}
	if yf != nil {
		jb.yf = yf
	}
	return true
}

// lookup is the identifier row of a key at the sources: the contract of the key, with the con id the job knows.
func (j *job) lookup(_ sources.SeriesKind, key string) (shared.Identifier, bool) {
	t, ok := j.byKey[key]
	if !ok {
		return shared.Identifier{}, false
	}
	c := t.contract
	j.mu.Lock()
	if id, ok := j.conIDs[key]; ok && id != 0 {
		c.ConID = id // the table's id, which wins over the one settings.underlying carries
	}
	j.mu.Unlock()
	return shared.Identifier{SecType: c.SecType, Symbol: c.Symbol, Exchange: c.Exchange, Currency: c.Currency, ConID: c.ConID}, true
}

// lookupYF is the identifier row of a key at yfinance: the contract of the key with the sym_yfinance symbol that
// yfinanceBars read from the identifier table for this fetch. A key whose table has no such row is not found.
func (j *job) lookupYF(kind sources.SeriesKind, key string) (shared.Identifier, bool) {
	id, ok := j.lookup(kind, key)
	if !ok {
		return id, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.yfSkip[key] {
		return shared.Identifier{}, false
	}
	if sym, ok := j.yfSyms[key]; ok {
		id.Symbol = sym
	}
	return id, true
}

// yfinanceSymbol reads the sym_yfinance of the key from the identifier table. A job whose store keeps no table
// asks with the symbol of the contract; a table with no row for the key is logged with the reason and the key is not asked.
func (r *runState) yfinanceSymbol(ctx context.Context, key string) error {
	j := r.j
	book, ok := j.res.(shared.SchemeBook)
	t, known := j.byKey[key]
	if !ok || !known {
		return nil
	}
	v, found, err := book.SchemeIdentifier(ctx, t.spec.Type, t.spec.Name, "sym_yfinance")
	if err != nil {
		return fmt.Errorf("read sym_yfinance of %s: %w", key, err)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.yfSkip[key] = !found || v == ""
	if j.yfSkip[key] {
		j.log.Warn("finding: no sym_yfinance in the identifier table; yfinance is not asked",
			"finding", "missing_identifier", "key", key, "scheme", "sym_yfinance", "name", t.spec.Name)
		return nil
	}
	j.yfSyms[key] = v
	return nil
}

// history asks the adapter for the daily bars of the current key: days calendar days ending at end (YYYY-MM-DD), or
// at the run day when end is empty. Only the trades and adjusted_last kinds exist.
func (r *runState) history(ctx context.Context, kind broker.BarKind, days int, end string) ([]broker.Bar, error) {
	if end == "" {
		end = string(r.day)
	}
	to, err := time.Parse(dayLayout, end)
	if err != nil {
		return nil, newErr(contracts.Permanent, "bad day")
	}
	req := sources.SeriesRequest{
		Kind: sources.KindBar, Key: r.key, From: contracts.Day(to.AddDate(0, 0, 1-days).Format(dayLayout)), To: contracts.Day(end),
	}
	if kind == broker.BarAdjustedLast {
		req.Basis = sources.BasisAdjusted
	} else if kind != broker.BarTrades {
		return nil, newErr(contracts.Permanent, "bar kind %d is not served", kind)
	}
	rows, err := r.j.ibkr.Fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	bars := make([]broker.Bar, 0, len(rows))
	for _, row := range rows {
		b := broker.Bar{
			Day: string(row.Day), Open: row.Values["open"], High: row.Values["high"], Low: row.Values["low"], Close: row.Values["close"],
		}
		if v, ok := row.Values["volume"]; ok {
			b.Volume = &v
		}
		bars = append(bars, b)
	}
	return bars, nil
}

// yfinanceBars asks the yfinance adapter for the pair from the day from to the run day, with actions and the adjusted
// close, and returns the rows as a bar result. An error that names a code (sources.CodedError) is an unanswered pair.
func (r *runState) yfinanceBars(ctx context.Context, key string, pair sources.BarPair, from contracts.Day) (sources.BarResult, error) {
	if err := r.yfinanceSymbol(ctx, key); err != nil {
		return sources.BarResult{}, err
	}
	rows, err := r.j.yf.Fetch(ctx, sources.SeriesRequest{
		Kind: sources.KindBar, Key: key, From: from, To: r.day, Adjusted: true, Actions: true,
	})
	if err != nil {
		if errors.Is(err, sources.ErrNotServed) {
			return sources.BarResult{Unanswered: []sources.BarUnanswered{{Pair: pair, Code: sources.BarCodeNoData}}}, nil
		}
		if coded, ok := errors.AsType[sources.CodedError](err); ok {
			return sources.BarResult{Unanswered: []sources.BarUnanswered{{Pair: pair, Code: coded.ErrorCode()}}}, nil
		}
		return sources.BarResult{}, fmt.Errorf("yfinance adapter: %w", err)
	}
	var res sources.BarResult
	for _, row := range rows {
		if kind, ok := row.Values["action"]; ok {
			res.Actions = append(res.Actions, sources.RefAction{Pair: pair, Day: row.Day, Kind: kind, Value: row.Values["value"]})
			continue
		}
		res.Bars = append(res.Bars, sources.RefBar{
			Pair: pair, Day: row.Day, Close: row.Values["close"], Open: row.Values["open"], High: row.Values["high"],
			Low: row.Values["low"], Volume: row.Values["volume"], AdjClose: row.Values["adj_close"],
		})
	}
	return res, nil
}

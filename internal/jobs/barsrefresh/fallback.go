package barsrefresh

import (
	"context"
	"errors"
	"fmt"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
)

const (
	sourceYfinance = "yfinance"

	codeSourceFailed = "source_failed"

	// histDownAfter is the number of history retries one run makes: each waits retryPause.
	histDownAfter = 2
)

// WithFallback sets the yfinance source and the session calendar of a job built by New and returns it:
// a key with a yfinance route (USD or JPY stock or ETF) then gets its trades and adjusted_last bars from src
// and asks IB for none (docs/design/stock-history-yfinance.md, Decisions 1 to 6). A nil src or cal, or a job of another
// package, is an error.
func WithFallback(j contracts.Job, src sources.BarSource, cal clock.Calendar) (contracts.Job, error) {
	if src == nil || cal == nil {
		return nil, errors.New("barsrefresh: the fallback needs a bar source and a calendar")
	}
	jb, ok := j.(*job)
	if !ok {
		return nil, errors.New("barsrefresh: the fallback attaches only to a job built by New")
	}
	jb.yf, jb.cal = shared.NewYFinanceAdapter(src, shared.IdentifierFunc(jb.lookupYF), jb.clk), cal
	return jb, nil
}

// pairOf maps the contract of a key to the pair the source is asked: an index, and a currency other
// than USD and JPY, have none.
func pairOf(c broker.Contract) (sources.BarPair, bool) {
	cl, err := classOf(c)
	if err != nil || cl.Kind == instrumentclass.KindIndex || c.Symbol == "" {
		return sources.BarPair{}, false
	}
	if cl.Market != instrumentclass.MarketUS && cl.Market != instrumentclass.MarketJP {
		return sources.BarPair{}, false
	}
	return sources.BarPair{Symbol: c.Symbol, Currency: c.Currency}, true
}

// classOf is the class instrumentclass gives the contract of a key, from its stored sec type.
func classOf(c broker.Contract) (instrumentclass.Class, error) {
	return instrumentclass.Classify(instrumentclass.Input{Kind: c.SecType, Currency: c.Currency, Exchange: c.Exchange, Symbol: c.Symbol})
}

// calendarOf is the session calendar of a contract; false for one with no calendar (an fx pair).
func calendarOf(c broker.Contract) (string, bool) {
	cl, err := classOf(c)
	if err != nil || cl.Calendar == "" {
		return "", false
	}
	return cl.Calendar, true
}

// isJP reports a contract of the Tokyo market.
func isJP(c broker.Contract) bool {
	cl, err := classOf(c)
	return err == nil && cl.Market == instrumentclass.MarketJP
}

// sessionClosed reports whether the session of day in the calendar of currency is over: a day that is
// no session, or whose close is still ahead of the clock (a half day closes at its early close), is not.
func (r *runState) sessionClosed(ctx context.Context, c broker.Contract, day contracts.Day) (bool, error) {
	id, ok := calendarOf(c)
	if !ok {
		return false, fmt.Errorf("no session calendar for %s %s", c.SecType, c.Symbol)
	}
	s, err := r.j.cal.Session(ctx, id, day)
	if err != nil {
		return false, err
	}
	return s.IsSession && !r.j.clk.Now().Before(s.CloseAt), nil
}

// hasSource reports whether a row of rows has the given source.
func hasSource(rows []contracts.PriceBar, source string) bool {
	for _, r := range rows {
		if string(r.Source) == source {
			return true
		}
	}
	return false
}

// Presence says whether a key (as the contract names it) has a usable bar for a day. It is package presence, handed
// in by cmd/ot, so that the job does not decide on its own what is present.
type Presence interface {
	Present(ctx context.Context, key string, day contracts.Day) (bool, error)
}

// WithPresence sets the Presence of a job built by New and returns it. A nil p, or a job of another package, is an
// error.
func WithPresence(j contracts.Job, p Presence) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || p == nil {
		return nil, errors.New("barsrefresh: presence needs a job built by New and a presence source")
	}
	jb.pres = p
	return jb, nil
}

// WithMarket makes j, a job built by New, the instance of one market: it runs under m.ID, on the calendar and offset
// of m, and plans only the keys whose contract has a calendar m takes. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("barsrefresh: a market needs a job built by New, an id and a calendar")
	}
	jb.m.ID = m.ID
	jb.m.Schedule.Calendar, jb.m.Schedule.Offset = m.Calendar, m.Offset
	keys := jb.keys[:0:0]
	for _, k := range jb.keys {
		cal, _ := calendarOf(jb.byKey[k].contract)
		if m.Takes(cal) {
			keys = append(keys, k)
		}
	}
	jb.keys = keys
	return jb, nil
}

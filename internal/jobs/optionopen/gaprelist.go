package optionopen

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// gapRelister lists, at the open, the side of the open band (k of the plan, 1.4) that the stored contracts of a
// stock do not cover: a gap that appears after the zone relist of the pre-open listing cannot be seen by it. It asks
// ListContracts once per (expiry, side) with the strike left empty, in the standard class only, and stores the new
// contracts that lie in the band through the path of the con id fill. The pace is the pre-open listing's: a timeout
// is followed by listPause and stopAfterTimeouts in a row stop the relist; the budget of the run bounds it.
// A failed call never fails the capture: the group is logged as incomplete.
type gapRelister struct {
	fill  *conidFiller
	pause func(ctx context.Context, d time.Duration) error
	log   *slog.Logger

	touts   int
	stopped bool
}

// newGapRelister is nil without a con id filler (no listing broker or no write ports). Log may be nil.
func newGapRelister(fill *conidFiller, pause func(ctx context.Context, d time.Duration) error, log *slog.Logger) *gapRelister {
	if fill == nil {
		return nil
	}
	return &gapRelister{fill: fill, pause: pause, log: log}
}

// gapSide is one side of one group that the stored contracts do not cover; lo and hi bound the strikes still to list.
type gapSide struct {
	expiry contracts.Day
	class  string
	right  string
	lo, hi float64
}

// sides are the groups of the stored chain whose open band reaches past the stored strikes, by expiry then side.
func (c *Core) gapSides(day time.Time, spot float64, ts []Target, refs []openquote.OptionRef) []gapSide {
	n := c.nameInput(spot, ts)
	sigma, _ := ResolveSigma(n.PriorCloseSigma, n.LastKnownSigma)
	planned := float64(ts[0].Item.PlannedSpot) // only a band that moved past the planned one is a gap
	type span struct {
		minPut, maxCall float64
		puts, calls     bool
	}
	spans := map[string]*span{}
	var keys []string
	for _, r := range refs {
		if r.TradingClass != ts[0].Symbol {
			continue // only the standard class is listed
		}
		k := string(r.Expiry) + "|" + r.TradingClass
		sp := spans[k]
		if sp == nil {
			sp = &span{minPut: math.Inf(1), maxCall: math.Inf(-1)}
			spans[k] = sp
			keys = append(keys, k)
		}
		v := strikeValue(r.Strike)
		switch {
		case r.Right == string(Put):
			sp.minPut, sp.puts = math.Min(sp.minPut, v), true
		case r.Right == string(Call):
			sp.maxCall, sp.calls = math.Max(sp.maxCall, v), true
		}
	}
	sort.Strings(keys)
	p := c.Params
	var out []gapSide
	for _, k := range keys {
		exp, class := contracts.Day(k[:10]), k[11:]
		et, err := dayTime(exp)
		if err != nil {
			continue
		}
		dte := dteOf(day, et)
		if dte < p.MinDTE || dte > p.MaxDTE {
			continue
		}
		sp := spans[k]
		plo, _ := Band(planned, sigma, dte, p.PutK)
		_, phiCall := Band(planned, sigma, dte, p.CallK)
		if lo, _ := Band(spot, sigma, dte, p.PutK); sp.puts && sp.minPut > lo+eps && lo < plo-eps {
			out = append(out, gapSide{expiry: exp, class: class, right: string(Put), lo: lo, hi: sp.minPut})
		}
		if _, hi := Band(spot, sigma, dte, p.CallK); n.HasPosition && sp.calls && sp.maxCall < hi-eps && hi > phiCall+eps {
			out = append(out, gapSide{expiry: exp, class: class, right: string(Call), lo: sp.maxCall, hi: hi})
		}
	}
	return out
}

// relist lists the sides of the open band the stored chain refs lacks and returns the contracts it stored, with
// their con ids by instrument id. It never returns an error: what it could not list is logged.
func (g *gapRelister) relist(ctx context.Context, c *Core, st *runState, day time.Time, spot float64, ts []Target,
	refs []openquote.OptionRef) ([]openquote.OptionRef, map[int64]int64) {
	if g == nil {
		return nil, nil
	}
	var added []openquote.OptionRef
	known := map[int64]int64{}
	for _, s := range c.gapSides(day, spot, ts, refs) {
		if reason := g.halt(ctx, c, st); reason != "" {
			g.incomplete(ts[0].Symbol, s, reason)
			continue
		}
		got, err := g.fill.lister.ListContracts(ctx, ts[0].Under, s.expiry, s.right, s.class)
		if err != nil {
			g.incomplete(ts[0].Symbol, s, g.callErr(ctx, err))
			continue
		}
		g.touts = 0
		fresh := g.store(ctx, ts, s, got, known)
		added = append(added, fresh...)
		g.logger().Info("open gap relist", "symbol", ts[0].Symbol, "expiry", string(s.expiry), "class", s.class, "side", s.right, "new", len(fresh))
	}
	return added, known
}

// store writes the contracts of an answer that lie in the missing range of the side and are not stored yet.
func (g *gapRelister) store(ctx context.Context, ts []Target, s gapSide, got []broker.Contract, known map[int64]int64) []openquote.OptionRef {
	var out []openquote.OptionRef
	for _, lc := range got {
		v := strikeValue(lc.Strike)
		if lc.Right != s.right || lc.ConID <= 0 || v < s.lo-eps || v > s.hi+eps || v == s.lo && s.right == string(Call) || v == s.hi && s.right == string(Put) {
			continue
		}
		ref := openquote.OptionRef{Currency: lc.Currency, Exchange: lc.Exchange, TradingClass: s.class, Multiplier: lc.Multiplier,
			Expiry: s.expiry, Strike: lc.Strike, Right: s.right}
		if ref.Currency == "" {
			ref.Currency = ts[0].Currency
		}
		uid := int64(ts[0].Item.UnderlyingID)
		iid, err := g.fill.store(ctx, ts[0].Under, uid, ref, lc)
		if err != nil {
			continue
		}
		ref.InstrumentID, ref.UnderlyingID = iid, uid
		known[iid] = lc.ConID
		out = append(out, ref)
	}
	return out
}

// halt says why no call may be made now, or "".
func (g *gapRelister) halt(ctx context.Context, c *Core, st *runState) string {
	switch {
	case g.stopped:
		return "stopped"
	case ctx.Err() != nil:
		return "cancelled"
	case c.budgetSpent(st):
		return reasonBudget
	}
	return ""
}

// callErr is the backoff of the pre-open listing (listRun.callErr): not served and a down broker stop the relist; a
// timeout is followed by the pause and two in a row stop it; any other error only leaves the group incomplete.
func (g *gapRelister) callErr(ctx context.Context, err error) string {
	var te contracts.TypedError
	switch {
	case errors.Is(err, broker.ErrNotServed):
		g.stopped = true
		return reasonUnserved
	case errors.Is(err, context.DeadlineExceeded):
		g.touts++
		g.stopped = g.touts >= stopAfterTimeouts
		if perr := g.wait(ctx); perr != nil {
			g.stopped = true
		}
		return reasonTimeouts
	case errors.As(err, &te) && te.Kind() == contracts.Retryable:
		g.stopped = true
		return reasonBrokerDown
	}
	g.touts = 0
	return "error"
}

func (g *gapRelister) wait(ctx context.Context) error {
	if g.pause != nil {
		return g.pause(ctx, listPause)
	}
	tm := time.NewTimer(listPause)
	defer tm.Stop()
	select {
	case <-tm.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *gapRelister) incomplete(symbol string, s gapSide, reason string) {
	g.logger().Warn("open gap relist incomplete", "symbol", symbol, "expiry", string(s.expiry), "class", s.class, "side", s.right, "reason", reason)
}

func (g *gapRelister) logger() *slog.Logger {
	if g.log != nil {
		return g.log
	}
	return slog.Default()
}

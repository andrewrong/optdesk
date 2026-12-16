package optionnotice

import (
	"math/big"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// Margin sources of NoticeInput.Source.
const (
	sourceReal     = "real"
	sourceEstimate = "estimate"
)

// Reg T rates.
var (
	rateOTM   = big.NewRat(20, 100) // of the underlying price, less the out-of-the-money amount
	rateFloor = big.NewRat(10, 100) // of the strike (put) or the price (call)
	rateStock = big.NewRat(25, 100) // of the market value of a long stock, and of an exercised put's stock
	rateShort = big.NewRat(30, 100) // of the market value of a short stock
)

// marginUsage computes the margin usage notices of the alias. ok is false when the source is not real
// or estimate, or the figures it needs are missing; the caller then keeps the cash_short rule.
func marginUsage(in compute.NoticeInput, opts []held, day int, dayOK bool, p compute.NoticeParams) (*compute.MarginUsage, []compute.Notice, bool) {
	if in.Source != sourceReal && in.Source != sourceEstimate {
		return nil, nil, false
	}
	net, curr, ok := netLiquidation(in.Values)
	if !ok {
		return nil, nil, false
	}
	m := newMarginCalc(in, curr)
	m.premium = in.Source == sourceEstimate
	var maint *big.Rat
	if in.Source == sourceReal {
		if maint, ok = valueOf(in.Values, "MaintMarginReq", curr); !ok {
			return nil, nil, false
		}
	} else {
		maint = m.estimate(opts)
	}
	near := m.nearPuts(opts, day, dayOK, p.ExpiryDays)
	projected := new(big.Rat).Set(maint)
	for _, h := range near {
		projected.Add(projected, new(big.Rat).Neg(m.optionMargin(h, nil)))
		projected.Add(projected, m.exercised(h))
	}
	cur, proj := new(big.Rat).Quo(maint, net), new(big.Rat).Quo(projected, net)
	use := &compute.MarginUsage{Source: in.Source, Current: formatFixed(cur, 4), Projected: formatFixed(proj, 4),
		Missing: m.missingList()}
	use.Partial = len(use.Missing) > 0
	return use, usageNotices(use, cur, proj, len(near) > 0, p), true
}

// usageNotices raises margin_usage for the higher of cur and proj at or above the warn limit, or the idle
// info when cur is below the idle limit and no short put is near expiry.
func usageNotices(use *compute.MarginUsage, cur, proj *big.Rat, hasNear bool, p compute.NoticeParams) []compute.Notice {
	high := cur
	if proj.Cmp(high) > 0 {
		high = proj
	}
	sev := ""
	if act, ok := parseDec(p.UsageAct); ok && high.Cmp(act) >= 0 {
		sev = sevAct
	} else if warn, ok := parseDec(p.UsageWarn); ok && high.Cmp(warn) >= 0 {
		sev = sevWarn
	}
	if sev != "" {
		facts := []compute.NoticeFact{fact("source", use.Source), fact("current", use.Current), fact("projected", use.Projected),
			fact("warn", fixedText(p.UsageWarn)), fact("act", fixedText(p.UsageAct))}
		if use.Partial {
			facts = append(facts, fact("missing", strings.Join(use.Missing, ",")))
		}
		return []compute.Notice{{Code: "margin_usage", Severity: sev, Facts: facts}}
	}
	if idle, ok := parseDec(p.UsageIdle); ok && !hasNear && cur.Cmp(idle) < 0 {
		return []compute.Notice{{Code: "margin_idle", Severity: sevInfo, Facts: []compute.NoticeFact{
			fact("source", use.Source), fact("current", use.Current), fact("idle", fixedText(p.UsageIdle))}}}
	}
	return nil
}

// fixedText writes a threshold text with four decimals; a text that does not parse is returned as written.
func fixedText(s string) string {
	if r, ok := parseDec(s); ok {
		return formatFixed(r, 4)
	}
	return s
}

// netLiquidation is the first positive NetLiquidation value and its currency.
func netLiquidation(values []compute.NoticeValue) (*big.Rat, string, bool) {
	for _, v := range values {
		if v.Tag != "NetLiquidation" {
			continue
		}
		if r, ok := parseDec(v.Value); ok && r.Sign() > 0 {
			return r, v.Currency, true
		}
	}
	return nil, "", false
}

func valueOf(values []compute.NoticeValue, tag, currency string) (*big.Rat, bool) {
	for _, v := range values {
		if v.Tag != tag || v.Currency != currency {
			continue
		}
		if r, ok := parseDec(v.Value); ok && r.Sign() >= 0 {
			return r, true
		}
	}
	return nil, false
}

// marginCalc holds the closes, the stock held and the symbols left out of one alias.
type marginCalc struct {
	currency string
	closes   map[string]*big.Rat
	shares   map[string]*big.Rat // long shares not yet used to cover a call
	stocks   []stockHeld
	missing  map[string]bool
	premium  bool // add the option premium (the mark price) to the margin of a short option: the estimate source
}

type stockHeld struct {
	symbol string
	qty    *big.Rat
}

func newMarginCalc(in compute.NoticeInput, currency string) *marginCalc {
	m := &marginCalc{currency: currency, closes: map[string]*big.Rat{}, shares: map[string]*big.Rat{}, missing: map[string]bool{}}
	for _, c := range in.Closes {
		if r, ok := parseDec(c.Price); ok && r.Sign() > 0 && m.closes[c.Symbol] == nil {
			m.closes[c.Symbol] = r
		}
	}
	for _, p := range in.Positions {
		if !strings.EqualFold(p.SecType, instrumentclass.SecTypeStock) || p.Symbol == "" || p.Currency != currency {
			continue
		}
		q, ok := parseDec(p.Quantity)
		if !ok || q.Sign() == 0 {
			continue
		}
		m.stocks = append(m.stocks, stockHeld{symbol: p.Symbol, qty: q})
		if q.Sign() > 0 {
			if m.shares[p.Symbol] == nil {
				m.shares[p.Symbol] = new(big.Rat)
			}
			m.shares[p.Symbol].Add(m.shares[p.Symbol], q)
		}
	}
	return m
}

func (m *marginCalc) missingList() []string {
	out := make([]string, 0, len(m.missing))
	for s := range m.missing {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// estimate is the Reg T maintenance margin of the stock and short options held, in the currency of the alias.
func (m *marginCalc) estimate(opts []held) *big.Rat {
	total := new(big.Rat)
	for _, s := range m.stocks {
		px := m.closes[s.symbol]
		if px == nil {
			m.missing[s.symbol] = true
			continue
		}
		value := new(big.Rat).Mul(px, new(big.Rat).Abs(s.qty))
		rate := rateStock
		if s.qty.Sign() < 0 {
			rate = rateShort
		}
		total.Add(total, value.Mul(value, rate))
	}
	for _, h := range opts {
		if h.short() && h.currency == m.currency {
			total.Add(total, m.optionMargin(h, m.coverOf(h)))
		}
	}
	return total
}

// coverOf is the contract count of a short call covered by shares held, taking them from the pool;
// nil for a put.
func (m *marginCalc) coverOf(h held) *big.Rat {
	if h.right != "C" {
		return nil
	}
	pool := m.shares[h.symbol]
	if pool == nil {
		return new(big.Rat)
	}
	n := new(big.Int).Quo(new(big.Rat).Quo(pool, h.mult).Num(), new(big.Rat).Quo(pool, h.mult).Denom())
	covered := new(big.Rat).SetInt(n)
	if covered.Cmp(h.absQty()) > 0 {
		covered.Set(h.absQty())
	}
	pool.Sub(pool, new(big.Rat).Mul(covered, h.mult))
	return covered
}

// optionMargin is the margin of a short option position; covered is the contracts of a call that shares
// cover (nil is none). A missing close leaves the symbol in the missing list and counts 0.
func (m *marginCalc) optionMargin(h held, covered *big.Rat) *big.Rat {
	px := m.closes[h.symbol]
	if px == nil {
		m.missing[h.symbol] = true
		return new(big.Rat)
	}
	otm := new(big.Rat)
	floorBase := h.strike
	if h.right == "P" {
		otm.Sub(px, h.strike)
	} else {
		otm.Sub(h.strike, px)
		floorBase = px
	}
	if otm.Sign() < 0 {
		otm.SetInt64(0)
	}
	per := new(big.Rat).Mul(px, rateOTM)
	per.Sub(per, otm)
	if f := new(big.Rat).Mul(floorBase, rateFloor); per.Cmp(f) < 0 {
		per = f
	}
	n := h.absQty()
	if covered != nil {
		n = new(big.Rat).Sub(n, covered)
	}
	per.Add(per, m.premiumOf(h))
	per.Mul(per, h.mult)
	return per.Mul(per, n)
}

// premiumOf is the mark price added to the margin per unit of an estimated short option; a missing mark counts 0
// and lists the contract.
func (m *marginCalc) premiumOf(h held) *big.Rat {
	if !m.premium {
		return new(big.Rat)
	}
	if h.mark == nil {
		m.missing[h.contract()] = true
		return new(big.Rat)
	}
	return h.mark
}

// exercised is the stock margin after a short put is exercised: 25% of strike x multiplier x contracts.
func (m *marginCalc) exercised(h held) *big.Rat {
	return new(big.Rat).Mul(h.exposure(), rateStock)
}

// nearPuts are the short puts of the alias's currency expiring from the build day to limit days after it.
func (m *marginCalc) nearPuts(opts []held, day int, dayOK bool, limit int) []held {
	var out []held
	for _, h := range opts {
		if dayOK && h.short() && h.right == "P" && h.currency == m.currency && h.expDays >= day && h.expDays-day <= limit {
			out = append(out, h)
		}
	}
	return out
}

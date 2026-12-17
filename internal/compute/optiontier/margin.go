package optiontier

import (
	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// Reasons a margin figure is unknown (the cash reasons no_cash, other_currency and bad_input are shared).
const whyNoMargin = "no_margin"

// Reg T short put margin: the larger of 20% of the spot less the out-of-the-money amount and 10% of the strike,
// plus the premium, all times the multiplier.
var (
	regTSpotShare   = decimal.RequireFromString("0.2")
	regTStrikeShare = decimal.RequireFromString("0.1")
)

// marginAcct is the margin figure of one alias, parsed.
type marginAcct struct {
	alias, source string
	nlv, maint    decimal.Decimal
	known         bool
}

// buildMargins parses the margin figures of the aliases whose source is real or estimate; any other source
// (cash) is left out, so the alias keeps the cash rule. A figure that cannot be read is kept as unknown.
func buildMargins(in []optiontierapi.AccountMargin, p optiontierapi.Params) []marginAcct {
	out := make([]marginAcct, 0, len(in))
	for _, m := range in {
		if m.Source != optiontierapi.SourceReal && m.Source != optiontierapi.SourceEstimate {
			continue
		}
		a := marginAcct{alias: m.Alias, source: m.Source}
		nlv, okN := parse(m.NLV)
		maint, okM := parse(m.Maint)
		if okN && okM && nlv.IsPositive() {
			a.nlv, a.maint, a.known = nlv, maint, true
		}
		out = append(out, a)
	}
	return out
}

func marginBuilt(ms []marginAcct) bool {
	for _, m := range ms {
		if m.known {
			return true
		}
	}
	return false
}

func marginOf(ms []marginAcct, alias string) (marginAcct, bool) {
	for _, m := range ms {
		if m.alias == alias {
			return m, true
		}
	}
	return marginAcct{}, false
}

// newPutMargin is the Reg T margin of one new short put; false when a figure of the row is missing.
func newPutMargin(n numbers) (decimal.Decimal, bool) {
	if !n.okSpot || !n.okStrike || !n.okBid {
		return decimal.Zero, false
	}
	otm := decimal.Max(n.spot.Sub(n.strike), decimal.Zero)
	base := decimal.Max(regTSpotShare.Mul(n.spot).Sub(otm), regTStrikeShare.Mul(n.strike))
	return base.Add(n.bid).Mul(n.mult), true
}

// marginCell is the verdict of one margin alias for a row: the usage after the new put against the two lines.
func marginCell(m marginAcct, row optiontierapi.Row, n numbers, usd bool, p optiontierapi.Params) optiontierapi.CashCell {
	cell := optiontierapi.CashCell{Alias: m.alias, Verdict: "unknown", Source: m.source}
	add, haveAdd := newPutMargin(n)
	switch {
	case !m.known:
		cell.Why = whyNoMargin
		return cell
	case !usd:
		cell.Why = whyOtherCurrency
		return cell
	case !haveAdd:
		cell.Why = greyBadInput
		return cell
	}
	usage := m.maint.Add(add).Div(m.nlv)
	warn, _ := parse(p.UsageWarn)
	act, _ := parse(p.UsageAct)
	cell.Usage = usage.StringFixed(4)
	switch {
	case usage.LessThanOrEqual(warn):
		cell.Verdict, cell.Level = "fits", "ok"
	case usage.LessThanOrEqual(act):
		cell.Verdict, cell.Level = "fits", "high"
	default:
		cell.Verdict, cell.Level = "short", "short"
	}
	return cell
}

// fundsOf is the one conclusion of the cells of a row and the alias that covers it. A cell that covers the row
// wins over none: a margin account with ok usage first, then a cash account, then a margin account with high
// usage. With none covering, a short margin account, then a short cash account, else unknown.
func fundsOf(cells []optiontierapi.CashCell) (funds, alias string) {
	pick := func(match func(optiontierapi.CashCell) bool) (string, bool) {
		for _, c := range cells {
			if match(c) {
				return c.Alias, true
			}
		}
		return "", false
	}
	margin := func(level string) func(optiontierapi.CashCell) bool {
		return func(c optiontierapi.CashCell) bool { return c.Source != "" && c.Level == level }
	}
	cash := func(verdict string) func(optiontierapi.CashCell) bool {
		return func(c optiontierapi.CashCell) bool { return c.Source == "" && c.Verdict == verdict }
	}
	steps := []struct {
		funds string
		match func(optiontierapi.CashCell) bool
		fits  bool
	}{
		{optiontierapi.FundsMarginOK, margin("ok"), true},
		{optiontierapi.FundsCashOK, cash("fits"), true},
		{optiontierapi.FundsMarginHigh, margin("high"), true},
		{optiontierapi.FundsMarginShort, margin("short"), false},
		{optiontierapi.FundsCashShort, cash("short"), false},
	}
	for _, st := range steps {
		if a, ok := pick(st.match); ok {
			if st.fits {
				return st.funds, a
			}
			return st.funds, ""
		}
	}
	return optiontierapi.FundsUnknown, ""
}

// fundsBadges adds the badges of the funds conclusion: margin_high when the best account is high, margin_short
// when a margin account is short and none covers the row, cash_short for a cash account that is short (or has no
// figure for the row) and none covers it.
func (s *rowState) fundsBadges(built bool) {
	if !built {
		return
	}
	switch s.v.Funds {
	case optiontierapi.FundsMarginOK, optiontierapi.FundsCashOK:
	case optiontierapi.FundsMarginHigh:
		s.look[badgeMarginHigh] = true
	case optiontierapi.FundsMarginShort:
		s.look[badgeMarginShort] = true
		for _, c := range s.v.Cash {
			if c.Source == "" && c.Verdict == "short" {
				s.look[badgeCashShort] = true
			}
		}
	default:
		s.look[badgeCashShort] = true
	}
}

package optiontier

import (
	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// Reasons an alias figure is unknown.
const (
	whyNoCash        = "no_cash"
	whyNotUSD        = "not_usd"
	whyStaleCash     = "stale_cash"
	whyOtherCurrency = "other_currency"

	currencyUSD = "USD"

	// secTypeOption is the sec_type word the account store keeps for an option position.
	secTypeOption = "option"
)

// aliasCash is the figure of one alias: known with its free and committed cash, or unknown with a reason.
type aliasCash struct {
	alias     string
	known     bool
	free      decimal.Decimal
	committed decimal.Decimal
	why       string
}

// buildAccounts gives one aliasCash per account in input order. free is Cash minus the sum of
// strike x multiplier x |quantity| of the short puts (SecType option, Right put, as the account store holds them, Quantity below 0) in USD.
// The reasons are tried in the order no_cash, not_usd, stale_cash, other_currency. A short put whose
// strike or multiplier is not a number cannot be netted, so its alias is unknown with no_cash.
func buildAccounts(in []optiontierapi.AccountCash, p optiontierapi.Params) []aliasCash {
	out := make([]aliasCash, 0, len(in))
	for _, a := range in {
		out = append(out, buildAlias(a, p))
	}
	return out
}

func buildAlias(a optiontierapi.AccountCash, p optiontierapi.Params) aliasCash {
	res := aliasCash{alias: a.Alias}
	cash, ok := parse(a.Cash)
	switch {
	case !ok:
		res.why = whyNoCash
		return res
	case a.Currency != currencyUSD:
		res.why = whyNotUSD
		return res
	case a.AgeDays > p.MaxCashAgeDays:
		res.why = whyStaleCash
		return res
	}
	committed := decimal.Zero
	for _, pos := range a.Positions {
		if pos.SecType != secTypeOption || pos.Right != "put" {
			continue
		}
		qty, ok := parse(pos.Quantity)
		if !ok || !qty.IsNegative() {
			continue
		}
		if pos.Currency != currencyUSD {
			res.why = whyOtherCurrency
			return res
		}
		strike, okS := parse(pos.Strike)
		mult, okM := parse(pos.Multiplier)
		if !okS || !okM {
			res.why = whyNoCash
			return res
		}
		committed = committed.Add(strike.Mul(mult).Mul(qty.Abs()))
	}
	res.known, res.committed, res.free = true, committed, cash.Sub(committed)
	return res
}

func cashBuilt(accts []aliasCash) bool {
	for _, a := range accts {
		if a.known {
			return true
		}
	}
	return false
}

// isUSD: the row is priced in USD; an empty currency means USD.
func isUSD(r optiontierapi.Row) bool { return r.Currency == "" || r.Currency == currencyUSD }

// need is strike x multiplier, the full cash a short put secures.
func (n numbers) need() (decimal.Decimal, bool) {
	if !n.okStrike {
		return decimal.Zero, false
	}
	return n.strike.Mul(n.mult), true
}

// fundsEnv is what the funds verdict of a row reads: the cash figure and the margin figure of each alias.
type fundsEnv struct {
	accts   []aliasCash
	margins []marginAcct
	built   bool // some alias has a figure
}

// writeCash fills the cash cells (cash and margin accounts), the FitAlias, the Funds and, with no figure built,
// the info cash_unknown.
func writeCash(s *rowState, n numbers, env fundsEnv, p optiontierapi.Params) {
	need, haveNeed := n.need()
	usd := isUSD(s.row)
	s.v.Cash = make([]optiontierapi.CashCell, 0, len(env.accts)+len(env.margins))
	for _, a := range env.accts {
		if m, ok := marginOf(env.margins, a.alias); ok {
			s.v.Cash = append(s.v.Cash, marginCell(m, s.row, n, usd, p))
			continue
		}
		s.v.Cash = append(s.v.Cash, cashCell(a, need, haveNeed, usd))
	}
	for _, m := range env.margins {
		if !hasAlias(env.accts, m.alias) {
			s.v.Cash = append(s.v.Cash, marginCell(m, s.row, n, usd, p))
		}
	}
	s.v.Funds, s.v.FitAlias = fundsOf(s.v.Cash)
	if !env.built {
		s.infos[infoCashUnknown] = true
	}
}

// cashCell is the cash verdict of one alias: free cash against the full strike x multiplier.
func cashCell(a aliasCash, need decimal.Decimal, haveNeed, usd bool) optiontierapi.CashCell {
	cell := optiontierapi.CashCell{Alias: a.alias, Verdict: "unknown", Why: a.why}
	switch {
	case !a.known:
	case !usd:
		cell.Why = whyOtherCurrency
	case !haveNeed:
		cell.Why = greyBadInput
		cell.Free, cell.Committed = a.free.String(), a.committed.String()
	default:
		cell.Why = ""
		cell.Free, cell.Committed = a.free.String(), a.committed.String()
		cell.Verdict = "short"
		if a.free.GreaterThanOrEqual(need) {
			cell.Verdict = "fits"
		}
	}
	return cell
}

func hasAlias(accts []aliasCash, alias string) bool {
	for _, a := range accts {
		if a.alias == alias {
			return true
		}
	}
	return false
}

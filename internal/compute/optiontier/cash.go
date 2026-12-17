package optiontier

import (
	"strconv"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// Reasons an alias figure is unknown.
const (
	whyNoCash        = "no_cash"
	whyNotUSD        = "not_usd"
	whyStaleCash     = "stale_cash"
	whyOtherCurrency = "other_currency"
	whyNoFX          = "no_fx"

	currencyUSD = "USD"
	currencyJPY = "JPY"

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
	fx      decimal.Decimal
	fxOK    bool // the USDJPY rate is set, positive and recent
}

// readFX parses the USDJPY rate of the input; it is usable when positive and at most MaxFXAgeDays old.
func readFX(in optiontierapi.Input) (decimal.Decimal, bool) {
	rate, ok := parse(in.USDJPY)
	if !ok || !rate.IsPositive() {
		return decimal.Zero, false
	}
	day, ok1 := dayNumber(string(in.Day))
	fxDay, ok2 := dayNumber(string(in.USDJPYDay))
	if !ok1 || !ok2 {
		return decimal.Zero, false
	}
	age := day - fxDay
	if age < 0 || age > optiontierapi.MaxFXAgeDays {
		return decimal.Zero, false
	}
	return rate, true
}

// dayNumber is the number of days from 1970-01-01 to a "YYYY-MM-DD" day (the proleptic Gregorian day count);
// false when the text is not a day. The package reads no clock and imports no time, so it counts days itself.
func dayNumber(s string) (int, bool) {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return 0, false
	}
	y, err1 := strconv.Atoi(s[:4])
	m, err2 := strconv.Atoi(s[5:7])
	d, err3 := strconv.Atoi(s[8:])
	if err1 != nil || err2 != nil || err3 != nil || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, false
	}
	if m <= 2 {
		y--
	}
	era := y / 400
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468, true
}

// inUSD is n with the money figures (spot, strike, bid, buy price) divided by the yen per dollar rate.
func (n numbers) inUSD(rate decimal.Decimal) numbers {
	n.spot, n.strike, n.bid, n.buy = n.spot.Div(rate), n.strike.Div(rate), n.bid.Div(rate), n.buy.Div(rate)
	return n
}

// comparable says whether the row's money can be set against USD funds, and why not when it cannot.
func (e fundsEnv) comparable(r optiontierapi.Row) (bool, string) {
	switch {
	case isUSD(r):
		return true, ""
	case r.Currency == currencyJPY && e.fxOK:
		return true, ""
	case r.Currency == currencyJPY:
		return false, whyNoFX
	}
	return false, whyOtherCurrency
}

// writeCash fills the cash cells (cash and margin accounts), the FitAlias, the Funds and, with no figure built,
// the info cash_unknown.
func writeCash(s *rowState, n numbers, env fundsEnv, p optiontierapi.Params) {
	usd, whyNot := env.comparable(s.row)
	if usd && !isUSD(s.row) {
		n = n.inUSD(env.fx)
	}
	need, haveNeed := n.need()
	s.v.Cash = make([]optiontierapi.CashCell, 0, len(env.accts)+len(env.margins))
	for _, a := range env.accts {
		if m, ok := marginOf(env.margins, a.alias); ok {
			s.v.Cash = append(s.v.Cash, marginCell(m, n, usd, whyNot, p))
			continue
		}
		s.v.Cash = append(s.v.Cash, cashCell(a, need, haveNeed, usd, whyNot))
	}
	for _, m := range env.margins {
		if !hasAlias(env.accts, m.alias) {
			s.v.Cash = append(s.v.Cash, marginCell(m, n, usd, whyNot, p))
		}
	}
	s.v.Funds, s.v.FitAlias = fundsOf(s.v.Cash)
	if !env.built {
		s.infos[infoCashUnknown] = true
	}
}

// cashCell is the cash verdict of one alias: free cash against the full strike x multiplier.
func cashCell(a aliasCash, need decimal.Decimal, haveNeed, usd bool, whyNot string) optiontierapi.CashCell {
	cell := optiontierapi.CashCell{Alias: a.alias, Verdict: "unknown", Why: a.why}
	switch {
	case !a.known:
	case !usd:
		cell.Why = whyNot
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

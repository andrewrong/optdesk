package cashvalue

import (
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
)

// The days two adjacent quarter ends may lie apart; a 14 week quarter is 98.
const (
	minQuarterDays = 60
	maxQuarterDays = 135
)

// figures are the numbers the model reads from one input.
type figures struct{ price, freeCash, recent, old, shares decimal.Decimal }

// read checks the input and returns its figures, or the reason code and its detail.
func read(in cashvalueapi.Input, s settings) (f figures, reason, detail string) {
	p := in.Params
	sic, err := strconv.Atoi(in.SIC)
	if err != nil {
		return f, cashvalueapi.ReasonMissingCell, "sic"
	}
	if sic >= p.FinancialSICFrom && sic <= p.FinancialSICTo {
		return f, cashvalueapi.ReasonFinancial, ""
	}
	if f.price, err = decimal.NewFromString(in.Price); err != nil || !f.price.IsPositive() {
		return f, cashvalueapi.ReasonBadPrice, ""
	}
	if len(in.Quarters) < p.MinQuarters {
		return f, cashvalueapi.ReasonTooFewQuarters, strconv.Itoa(len(in.Quarters))
	}
	qs := in.Quarters[:back+window]
	if label, ok := gap(qs); ok {
		return f, cashvalueapi.ReasonMissingCell, "quarter before " + label
	}
	if shareBasisChanged(qs[:window], s.jump) {
		return f, cashvalueapi.ReasonShareBasis, ""
	}
	var ok bool
	if f.freeCash, ok = sum(qs[:window], func(q companydataapi.Quarter) companydataapi.Cell { return q.FreeCash }); !ok {
		return f, cashvalueapi.ReasonMissingCell, "free_cash"
	}
	revenue := func(q companydataapi.Quarter) companydataapi.Cell { return q.Revenue }
	var okOld bool
	f.recent, ok = sum(qs[:window], revenue)
	f.old, okOld = sum(qs[back:], revenue)
	if !ok || !okOld || !f.old.IsPositive() {
		return f, cashvalueapi.ReasonMissingCell, "revenue"
	}
	if f.shares, ok = number(qs[0].SharesDiluted); !ok || !f.shares.IsPositive() {
		return f, cashvalueapi.ReasonMissingCell, "shares_diluted"
	}
	if !f.freeCash.IsPositive() {
		return f, cashvalueapi.ReasonNonPositiveFCF, ""
	}
	return f, "", ""
}

// gap returns the label of the quarter after which the next older one is not adjacent.
func gap(qs []companydataapi.Quarter) (string, bool) {
	for i := 1; i < len(qs); i++ {
		newer, errNewer := time.Parse(time.DateOnly, string(qs[i-1].PeriodEnd))
		older, errOlder := time.Parse(time.DateOnly, string(qs[i].PeriodEnd))
		days := int(newer.Sub(older).Hours() / 24)
		if errNewer != nil || errOlder != nil || days < minQuarterDays || days > maxQuarterDays {
			return qs[i-1].Label, true
		}
	}
	return "", false
}

// shareBasisChanged looks at the quarters whose cash is divided by the newest share count.
// Older quarters may still carry counts from before a split. A quarter without a count (Q4)
// is stepped over.
func shareBasisChanged(qs []companydataapi.Quarter, jump decimal.Decimal) bool {
	var last decimal.Decimal
	for _, q := range qs {
		if q.SharesDiluted.Why == companydataapi.WhyShareBasisChanged || q.EPSDiluted.Why == companydataapi.WhyShareBasisChanged {
			return true
		}
		n, ok := number(q.SharesDiluted)
		if !ok || !n.IsPositive() {
			continue
		}
		if last.IsPositive() && decimal.Max(n, last).GreaterThan(decimal.Min(n, last).Mul(one.Add(jump))) {
			return true
		}
		last = n
	}
	return false
}

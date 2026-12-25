package companyhealth

import (
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

// The days two adjacent quarter ends may lie apart; a 14 week quarter is 98.
const (
	minQuarterDays = 60
	maxQuarterDays = 135
)

// company is one input with what every item needs to know about it.
type company struct {
	in companyhealthapi.Input
	// quarters are the newest ones with no gap between them: the one i steps back is i quarters older.
	quarters  []companydataapi.Quarter
	knownSIC  bool
	financial bool
	neverPaid bool // no quarter of the input reports a dividend
}

func newCompany(in companyhealthapi.Input) company {
	sic, err := strconv.Atoi(in.SIC)
	return company{
		in: in, quarters: unbroken(in.Quarters), neverPaid: neverPaid(in.Quarters),
		knownSIC: err == nil, financial: err == nil && sic >= financialSICFrom && sic <= financialSICTo,
	}
}

// unbroken cuts the quarters before the first gap between two quarter ends.
func unbroken(qs []companydataapi.Quarter) []companydataapi.Quarter {
	for i := 1; i < len(qs); i++ {
		newer, errNewer := time.Parse(time.DateOnly, string(qs[i-1].PeriodEnd))
		older, errOlder := time.Parse(time.DateOnly, string(qs[i].PeriodEnd))
		days := int(newer.Sub(older).Hours() / 24)
		if errNewer != nil || errOlder != nil || days < minQuarterDays || days > maxQuarterDays {
			return qs[:i]
		}
	}
	return qs
}

func neverPaid(qs []companydataapi.Quarter) bool {
	for _, q := range qs {
		c := q.Dividends
		if c.Missing && c.Why == companydataapi.WhyNoFact {
			continue
		}
		if v, err := decimal.NewFromString(c.Value); c.Missing || err != nil || !v.IsZero() {
			return false
		}
	}
	return len(qs) > 0
}

// shareBasisChanged looks at the newest quarters up to the same one of last year: a cell that
// says so, or two successive counts too far apart. A quarter without a count is stepped over.
func (c company) shareBasisChanged() bool {
	var last decimal.Decimal
	for _, q := range c.quarters[:min(len(c.quarters), year+1)] {
		if q.SharesDiluted.Why == companydataapi.WhyShareBasisChanged || q.EPSDiluted.Why == companydataapi.WhyShareBasisChanged {
			return true
		}
		n, err := decimal.NewFromString(q.SharesDiluted.Value)
		if err != nil || !n.IsPositive() {
			continue
		}
		if last.IsPositive() && decimal.Max(n, last).GreaterThan(decimal.Min(n, last).Mul(one.Add(shareJumpLine))) {
			return true
		}
		last = n
	}
	return false
}

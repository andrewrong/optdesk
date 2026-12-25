package companyhealth

import (
	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

// current is the period of a figure that belongs to no quarter.
const current = "current"

// The quarters of one year, and how far back the same quarter of last year is.
const year = 4

// check builds one item while its numbers are read.
type check struct {
	c    company
	item companyhealthapi.Item

	missing string // the first thing the item lacks
}

func (c company) check(key string) *check {
	return &check{c: c, item: companyhealthapi.Item{Key: key}}
}

// lack remembers the first thing that is missing.
func (k *check) lack(name string) decimal.Decimal {
	if k.missing == "" {
		k.missing = name
	}
	return decimal.Zero
}

// note records one number the item read.
func (k *check) note(name, period, value string) {
	k.item.Figures = append(k.item.Figures, companyhealthapi.Figure{Name: name, Period: period, Value: value})
}

// input reads one number of the input that belongs to no quarter.
func (k *check) input(name, text string) decimal.Decimal {
	d := k.read(name, text)
	if text != "" {
		k.note(name, current, text)
	}
	return d
}

// label names the quarter i steps before the newest.
func (k *check) label(i int) string {
	q := k.c.quarters[i]
	if q.Label == "" {
		return string(q.PeriodEnd)
	}
	return q.Label
}

// period names the year of quarters ending i steps before the newest.
func (k *check) period(i int) string {
	if i+year > len(k.c.quarters) {
		return ""
	}
	return k.label(i+year-1) + ".." + k.label(i)
}

// read parses one number.
func (k *check) read(name, text string) decimal.Decimal {
	d, err := decimal.NewFromString(text)
	if err != nil {
		return k.lack(name)
	}
	return d
}

// price is the input price, which must be positive.
func (k *check) price() decimal.Decimal {
	d := k.input("price", k.c.in.Price)
	if !d.IsPositive() {
		return k.lack("price")
	}
	return d
}

// industrial says whether an item on cash flow or the balance sheet applies: not to a
// financial company. An unknown industry is a missing figure.
func (k *check) industrial() bool {
	if !k.c.knownSIC {
		k.lack("sic")
	}
	return !k.c.financial
}

// value reads one column of the quarter i steps before the newest.
func (k *check) value(i int, col column) decimal.Decimal {
	if i >= len(k.c.quarters) {
		return k.lack("quarters")
	}
	c := col.get(k.c.quarters[i])
	if c.Missing {
		return k.lack(col.name)
	}
	return k.read(col.name, c.Value)
}

// cell is value, recorded as a figure of the item.
func (k *check) cell(i int, col column) decimal.Decimal {
	d := k.value(i, col)
	if i < len(k.c.quarters) && !col.get(k.c.quarters[i]).Missing {
		k.note(col.name, k.label(i), col.get(k.c.quarters[i]).Value)
	}
	return d
}

// sum adds one column over the newest year; the total is recorded when all four are there.
func (k *check) sum(col column) decimal.Decimal {
	total, whole := decimal.Zero, true
	for i := range year {
		total = total.Add(k.value(i, col))
		whole = whole && i < len(k.c.quarters) && !col.get(k.c.quarters[i]).Missing
	}
	if whole {
		k.note(col.name, k.period(0), total.String())
	}
	return total
}

// balance reads the balance figure at the end of the quarter i steps before the newest.
func (k *check) balance(name string, series []companyhealthapi.Balance, i int) decimal.Decimal {
	if i >= len(k.c.quarters) {
		return k.lack("quarters")
	}
	for _, b := range series {
		if b.PeriodEnd == k.c.quarters[i].PeriodEnd {
			k.note(name, k.label(i), b.Value)
			return k.read(name, b.Value)
		}
	}
	return k.lack(name)
}

// base is d as the divisor of a quotient: a figure that is not positive cannot be one.
func (k *check) base(name string, d decimal.Decimal) decimal.Decimal {
	if !d.IsPositive() {
		return k.lack("non_positive_" + name)
	}
	return d
}

// versus is the figure an item is compared with, of the quarter i steps back.
func (k *check) versus(name string, i int, value string) companyhealthapi.Figure {
	f := companyhealthapi.Figure{Name: name, Value: value}
	if i < len(k.c.quarters) {
		f.Period = k.label(i)
	}
	return f
}

// passLine is a constant an item is compared with.
func passLine(value decimal.Decimal) companyhealthapi.Figure {
	return companyhealthapi.Figure{Name: "pass_line", Value: value.String()}
}

// judge closes the item: value rule against, pass or not.
func (k *check) judge(pass bool, rule, value string, against companyhealthapi.Figure) companyhealthapi.Item {
	if k.missing != "" {
		return k.noData(k.missing)
	}
	k.item.State = companyhealthapi.StateFail
	if pass {
		k.item.State = companyhealthapi.StatePass
	}
	k.item.Rule, k.item.Value, k.item.Against = rule, value, against
	return k.item
}

func (k *check) noData(reason string) companyhealthapi.Item {
	k.item.State, k.item.Reason = companyhealthapi.StateNoData, reason
	return k.item
}

func (k *check) notApplicable(reason string) companyhealthapi.Item {
	k.item.State, k.item.Reason = companyhealthapi.StateNotApplicable, reason
	return k.item
}

// ratio is a over b as printed; empty when b is zero.
func ratio(a, b decimal.Decimal) string {
	if b.IsZero() {
		return ""
	}
	return a.DivRound(b, 4).StringFixed(4)
}

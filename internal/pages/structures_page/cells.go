package structures_page

import (
	"encoding/json"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/shopspring/decimal"
)

// gap is the schema's Gap: a named reason in place of a figure.
type gap struct {
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

// usd is the schema's Usd cell; Value is the stored decimal text as a JSON number.
type usd struct {
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
	Unit  string      `json:"unit"`
}

const (
	reasonNoReader = "no_reader"
	reasonNoData   = "no_data"
	reasonNoRule   = "no_rule"
	reasonMissing  = "missing_input"
	reasonQuote    = "missing_quote"
)

var gapTexts = map[string]string{
	"missing_quote":        gapTextMissingQuote,
	"stale_input":          gapTextStaleQuote,
	"unsupported_currency": gapTextForeign,
	"no_rule":              gapTextNoRuleFigure,
	"no_data":              gapTextNoDataReason,
	"missing_input":        gapTextMissingIn,
	"no_reader":            gapTextNoReader,
}

func mkGap(reason string) gap {
	t, ok := gapTexts[reason]
	if !ok {
		reason, t = reasonNoData, gapTexts[reasonNoData]
	}
	return gap{Reason: reason, Text: t}
}

// cells turns the figures of one structure into cells. noQuotes is true when no quote reader is wired:
// a missing quote is then the gap no_reader.
type cells struct {
	noQuotes bool
	day      contracts.Day            // the page day, for the days to expiry
	exDiv    map[string]any           // the ex_dividend cell of each structure id, list only
	earnings map[string]contracts.Day // the next report day of each underlying symbol, list only
}

// reasonOf is the gap reason of a figure, or "" when it has a value.
func (c cells) reasonOf(f compute.FigureValue) string {
	if f.Gap == "" {
		if f.Value == "" {
			return reasonNoData
		}
		return ""
	}
	if f.Gap == reasonQuote && c.noQuotes {
		return reasonNoReader
	}
	return f.Gap
}

// moneyText is a figure as a money text with its currency symbol and 2 decimals; a text that is not a number is a gap.
func (c cells) moneyText(f compute.FigureValue, currency string) any {
	if r := c.reasonOf(f); r != "" {
		return mkGap(r)
	}
	t, err := shared.MoneyText(f.Value, currency)
	if err != nil {
		return mkGap(reasonMissing)
	}
	return t
}

// money is the Usd cell of a figure; a text that is not a number is a gap.
func (c cells) money(f compute.FigureValue) any {
	if r := c.reasonOf(f); r != "" {
		return mkGap(r)
	}
	n, ok := numberLiteral(f.Value)
	if !ok {
		return mkGap(reasonMissing)
	}
	d, err := decimal.NewFromString(f.Value)
	if err != nil {
		return mkGap(reasonMissing)
	}
	return usd{Value: n, Text: siteMoney(d), Unit: "usd"}
}

// listMoney is the Usd cell of a list figure: Value is the stored number, Text has two decimals
// (see siteMoney); a text that is not a number is a gap.
func (c cells) listMoney(f compute.FigureValue) any {
	cell := c.money(f)
	m, ok := cell.(usd)
	if !ok {
		return cell
	}
	d, err := decimal.NewFromString(string(m.Value))
	if err != nil {
		return mkGap(reasonMissing)
	}
	m.Text = siteMoney(d)
	return m
}

// siteMoney is the site's money text: "$", thousands separators, two decimals rounded half away from
// zero, and U+2212 before the dollar sign for a negative that does not round to zero.
func siteMoney(d decimal.Decimal) string {
	r := d.Round(2)
	digits := r.Abs().StringFixed(2)
	whole, frac, _ := strings.Cut(digits, ".")
	var b strings.Builder
	b.WriteString(shared.GroupDigits(whole))
	sign := ""
	if r.IsNegative() {
		sign = "−"
	}
	return sign + "$" + b.String() + "." + frac
}

// percent is the figure's ratio text moved two places; bad text is a gap, never a panic.
func (c cells) percent(f compute.FigureValue) any {
	if r := c.reasonOf(f); r != "" {
		return mkGap(r)
	}
	p, err := percentText(f.Value)
	if err != nil {
		return mkGap(reasonMissing)
	}
	return p
}

// moneyness names where the first sold leg stands, from the sign of the stored distance text alone:
// positive is out of the money for a put and a call alike.
func (c cells) moneyness(s compute.Structure) any {
	f := s.Figures.ExpiryDistance
	if r := c.reasonOf(f); r != "" {
		return mkGap(r)
	}
	if len(s.Legs) == 0 {
		return mkGap(reasonNoData)
	}
	if _, err := percentText(f.Value); err != nil {
		return mkGap(reasonMissing)
	}
	if strings.Trim(f.Value, "-0.") == "" {
		return moneyAt
	}
	if strings.HasPrefix(f.Value, "-") {
		return moneyIn
	}
	return moneyOut
}

// maxLossCell is max_loss; an unbounded naked call is shown as such.
func (c cells) maxLossCell(s compute.Structure) any { return c.maxLossWith(s, c.money) }

// listMaxLossCell is maxLossCell with the two-decimal text of the list.
func (c cells) listMaxLossCell(s compute.Structure) any { return c.maxLossWith(s, c.listMoney) }

func (c cells) maxLossWith(s compute.Structure, money func(compute.FigureValue) any) any {
	m := money(s.Figures.MaxLoss)
	if g, ok := m.(gap); ok && s.Kind == "naked_call" && g.Reason == reasonNoRule {
		return gap{Reason: reasonNoRule, Text: gapTextNoLimit}
	}
	return m
}

// compare is the compare row of a structure with exactly one sold leg and nothing else, else nil.
func (c cells) compare(s compute.Structure) *compare {
	if len(s.Legs) != 1 || s.ExitDTEParam == "" || s.CaptureParam == "" {
		return nil
	}
	captured, err := percentText(s.CaptureParam)
	if err != nil {
		captured = s.CaptureParam
	}
	return &compare{
		CloseCost: c.moneyText(s.Figures.CloseCost, s.Currency), RollNet: c.moneyText(s.Figures.RollNet, s.Currency),
		CashAfter: c.moneyText(s.Figures.CashAfter, s.Currency), RecentCommission: c.moneyText(s.Figures.RecentCommission, s.Currency),
		CapturedParam: "Earned ratio " + captured, ExitDTEParam: "Days before expiry " + s.ExitDTEParam,
	}
}

// compare is the schema's Compare; Sentence stays null, compute gives no sentence.
type compare struct {
	CloseCost        any     `json:"close_cost"`
	RollNet          any     `json:"roll_net"`
	CashAfter        any     `json:"cash_after"`
	RecentCommission any     `json:"recent_commission"`
	Sentence         *string `json:"sentence"`
	CapturedParam    string  `json:"captured_param"`
	ExitDTEParam     string  `json:"exit_dte_param"`
}

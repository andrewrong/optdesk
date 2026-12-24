package option_candidates_page

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/store"
)

// PutDistanceRules are the display thresholds of the short-put rows (owner decision of 12-15, docs/design/candidates-put-distance.md):
// a put whose strike is above spot x (1 - pct/100) is not shown. The zero value is replaced by the defaults.
type PutDistanceRules struct {
	USPct            string // US put, spot above buy price x ReasonableFactor
	ReasonablePct    string // US put, spot at or below buy price x ReasonableFactor
	ReasonableFactor string
	JPPct            string // every yen put
	Disabled         bool   // no filter and no threshold text (the older tests)
}

func (r PutDistanceRules) orDefault() PutDistanceRules {
	if r == (PutDistanceRules{}) {
		return PutDistanceRules{USPct: "10", ReasonablePct: "5", ReasonableFactor: "1.1", JPPct: "5"}
	}
	return r
}

const (
	distReasonReasonable    = "reasonable_price"
	distReasonJP            = "jp"
	defaultTabUS            = kindShortPut
	defaultTabJP            = kindShortPut + ":" + currencyJPY
	jpCloseHour, jpCloseMin = 15, 30
)

// putDistanceView is the threshold that applies to a company and how many of its puts it hid.
type putDistanceView struct {
	ThresholdPct string `json:"threshold_pct"`
	Reason       string `json:"reason,omitempty"`
	Hidden       int    `json:"hidden"`
	Text         string `json:"text"`
}

// putHiddenView is the count of hidden puts of a whole group, with one line per threshold.
type putHiddenView struct {
	Count int    `json:"count"`
	Text  string `json:"text"`
}

// thresholdOf is the threshold percent and reason of a company from its spot and buy price (nil when unknown).
func (r PutDistanceRules) thresholdOf(cur string, spot, buy *decimal.Decimal) (pct, reason string) {
	if cur == currencyJPY {
		return r.JPPct, distReasonJP
	}
	if spot != nil && buy != nil {
		f, err := decimal.NewFromString(r.ReasonableFactor)
		if err == nil && spot.LessThanOrEqual(buy.Mul(f)) {
			return r.ReasonablePct, distReasonReasonable
		}
	}
	return r.USPct, ""
}

// companySpot is the price a company's puts are measured against: the cached price, else the stored spot of its rows.
func companySpot(ctx context.Context, c Config, r store.Candidate) *decimal.Decimal {
	if c.CurrentPrice != nil {
		if p, ok, err := c.CurrentPrice(ctx, r.Issuer); ok && err == nil {
			if d, err := decimal.NewFromString(p.Price); err == nil {
				return &d
			}
		}
	}
	if r.Spot == nil {
		return nil
	}
	d, err := decimal.NewFromString(*r.Spot)
	if err != nil {
		return nil
	}
	return &d
}

func decimalOf(s *string) *decimal.Decimal {
	if s == nil {
		return nil
	}
	d, err := decimal.NewFromString(*s)
	if err != nil {
		return nil
	}
	return &d
}

// putDistanceResult is what the filter did: the rows kept and, per company, its threshold and hidden count.
type putDistanceResult struct {
	rows      []store.Candidate
	companies map[string]*putDistanceView
	order     []string // thresholds in first-seen order
	byPct     map[string]int
	hidden    int
}

// filterPuts keeps the rows whose strike is at most spot x (1 - threshold); a row of a company with no readable
// spot or whose strike is unreadable is kept.
func filterPuts(ctx context.Context, c Config, rows []store.Candidate, cur string) putDistanceResult {
	if c.PutDistance.Disabled {
		return putDistanceResult{rows: rows}
	}
	rules := c.PutDistance.orDefault()
	res := putDistanceResult{companies: map[string]*putDistanceView{}, byPct: map[string]int{}}
	type cinfo struct {
		spot *decimal.Decimal
		pct  string
		view *putDistanceView
	}
	infos := map[int]*cinfo{}
	for _, r := range rows {
		if _, ok := infos[r.UnderlyingID]; ok {
			continue
		}
		spot := companySpot(ctx, c, r)
		pricedRow := pricedOf(rows, strconv.Itoa(r.UnderlyingID), r)
		pct, reason := rules.thresholdOf(cur, spot, decimalOf(pricedRow.BuyPrice))
		v := &putDistanceView{ThresholdPct: pct, Reason: reason}
		infos[r.UnderlyingID] = &cinfo{spot: spot, pct: pct, view: v}
		res.companies[strconv.Itoa(r.UnderlyingID)] = v
	}
	for _, r := range rows {
		in := infos[r.UnderlyingID]
		if in.spot != nil && farTooClose(*in.spot, r.Strike, in.pct) {
			in.view.Hidden++
			res.hidden++
			if res.byPct[in.pct] == 0 {
				res.order = append(res.order, in.pct)
			}
			res.byPct[in.pct]++
			continue
		}
		res.rows = append(res.rows, r)
	}
	for _, v := range res.companies {
		v.Text = distText(v)
	}
	return res
}

// farTooClose reports that strike is above spot x (1 - pct/100); unreadable numbers are not too close.
func farTooClose(spot decimal.Decimal, strike, pct string) bool {
	k, err1 := decimal.NewFromString(strike)
	p, err2 := decimal.NewFromString(pct)
	if err1 != nil || err2 != nil {
		return false
	}
	limit := spot.Mul(decimal.NewFromInt(1).Sub(p.Div(decimal.NewFromInt(100))))
	return k.GreaterThan(limit)
}

func distText(v *putDistanceView) string {
	s := zhPutDistHead + v.ThresholdPct + zhPutDistMid + strconv.Itoa(v.Hidden) + zhPutDistTail
	switch v.Reason {
	case distReasonReasonable:
		s += zhPutDistReasonable
	case distReasonJP:
		s += zhPutDistJP
	}
	return s
}

// hiddenOf is the group line: one clause per threshold, nil when nothing was hidden.
func (r putDistanceResult) hiddenOf() *putHiddenView {
	if r.hidden == 0 {
		return nil
	}
	var text strings.Builder
	for i, pct := range r.order {
		if i > 0 {
			text.WriteString(zhPutDistSep)
		}
		text.WriteString(zhPutDistHead + pct + zhPutDistMid + strconv.Itoa(r.byPct[pct]) + zhPutDistTail)
	}
	return &putHiddenView{Count: r.hidden, Text: text.String()}
}

// apply writes the thresholds onto the strips of v and the group line.
func (r putDistanceResult) apply(v *tiersView) {
	if v == nil || r.companies == nil {
		return
	}
	for i := range v.Companies {
		v.Companies[i].PutDistance = r.companies[v.Companies[i].Key]
	}
	v.PutHidden = r.hiddenOf()
	if v.Overview == nil {
		return
	}
	for i := range v.Overview.Companies {
		c := &v.Overview.Companies[i]
		if d := r.companies[c.Key]; d != nil && d.Hidden > 0 {
			c.HiddenText = &d.Text
		}
	}
}

// defaultTabOf is the tab the page opens: the yen group before the Tokyo close of a weekday, else the US short puts.
func defaultTabOf(c Config, at time.Time) string {
	t := at.In(c.Zone)
	if c.CandCur == nil || t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return defaultTabUS
	}
	if t.Hour() < jpCloseHour || (t.Hour() == jpCloseHour && t.Minute() < jpCloseMin) {
		return defaultTabJP
	}
	return defaultTabUS
}

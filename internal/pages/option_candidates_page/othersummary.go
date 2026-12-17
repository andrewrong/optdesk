package option_candidates_page

import (
	"strings"

	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// otherCap is the most rows the not-passed table of a group carries; the rest are on the stock page.
const otherCap = 30

type otherReason struct {
	Code  string `json:"code"`
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// otherSummary is the size of the not-passed rows of a group and their blocking reasons, in Chinese.
type otherSummary struct {
	Total   int           `json:"total"`
	Reasons []otherReason `json:"reasons"`
	Note    string        `json:"note"`
}

var reasonZh = map[string]string{
	"no_buy_price":           otherZh_no_buy_price,
	"earnings_before_expiry": otherZh_earnings_before_expiry,
	"yield_below_cash":       otherZh_yield_below_cash,
	"stale_chain":            otherZh_stale_chain,
	"no_fx":                  otherZh_no_fx,
	"no_free_shares":         otherZh_no_free_shares,
	"strike_floor":           otherZh_strike_floor,
	"early_assignment_risk":  otherZh_early_assignment_risk,
	"no_quote":               otherZh_no_quote,
	"no_bid":                 otherZh_no_bid,
	"no_ask":                 otherZh_no_ask,
	"small_bid_size":         otherZh_small_bid_size,
	"wide_spread":            otherZh_wide_spread,
	"low_open_interest":      otherZh_low_open_interest,
	"delayed_data":           otherZh_delayed_data,
	"above_buy_price":        otherZh_above_buy_price,
	"earnings_unsupported":   otherZh_earnings_unsupported,
	"earnings_error":         otherZh_earnings_error,
	"no_earnings":            otherZh_no_earnings,
	"stale_earnings":         otherZh_stale_earnings,
	"beyond_horizon":         otherZh_beyond_horizon,
	"no_fit":                 otherZh_no_fit,
	"stale_account":          otherZh_stale_account,
	"no_account":             otherZh_no_account,
	"no_rate":                otherZh_no_rate,
	"stale_rate":             otherZh_stale_rate,
	"below_floor":            otherZh_below_floor,
	"no_floor":               otherZh_no_floor,
	"no_dividend_info":       otherZh_no_dividend_info,
	"stale_dividend":         otherZh_stale_dividend,
}

func reasonZhOf(code string) string {
	if s, ok := reasonZh[code]; ok {
		return s
	}
	return code
}

func reasonCodes(c store.Candidate) []string {
	gates, err := shared.ParseGates(c.Gates)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range reasonsOf(gates) {
		out = append(out, r.Code)
	}
	return out
}

// cappedOther keeps the otherCap rows with exactly one blocking reason, annualised yield high to low, and
// summarises all of rows. It returns nil, nil for no rows.
func cappedOther(rows []store.Candidate) ([]store.Candidate, *otherSummary) {
	if len(rows) == 0 {
		return nil, nil
	}
	counts := map[string]int{}
	var single []store.Candidate
	for _, c := range rows {
		codes := reasonCodes(c)
		for _, code := range codes {
			counts[code]++
		}
		if len(codes) <= 1 {
			single = append(single, c)
		}
	}
	single = topByYield(single, otherCap)
	s := &otherSummary{Total: len(rows), Reasons: []otherReason{}, Note: otherNoteZh}
	for code, n := range counts {
		s.Reasons = append(s.Reasons, otherReason{Code: code, Text: reasonZhOf(code), Count: n})
	}
	// insertion by count, high to low, then by code: the list is a few entries long
	for i := 1; i < len(s.Reasons); i++ {
		for j := i; j > 0 && reasonBefore(s.Reasons[j], s.Reasons[j-1]); j-- {
			s.Reasons[j], s.Reasons[j-1] = s.Reasons[j-1], s.Reasons[j]
		}
	}
	return single, s
}

func reasonBefore(x, y otherReason) bool {
	if x.Count != y.Count {
		return x.Count > y.Count
	}
	return x.Code < y.Code
}

// topByYield returns the n rows of the highest annualised yield, high to low; equal yields keep their
// order, and a row without a yield comes last. It keeps a short sorted list, so no row is compared twice.
func topByYield(rows []store.Candidate, n int) []store.Candidate {
	out := make([]store.Candidate, 0, n+1)
	for _, c := range rows {
		i := len(out)
		for i > 0 && yieldAfter(c, out[i-1]) {
			i--
		}
		if i >= n {
			continue
		}
		out = append(out, store.Candidate{})
		copy(out[i+1:], out[i:])
		out[i] = c
		if len(out) > n {
			out = out[:n]
		}
	}
	return out
}

// yieldAfter reports whether a has a strictly higher yield than b (a missing yield is the lowest).
func yieldAfter(a, b store.Candidate) bool {
	if a.AnnualizedYield == nil {
		return false
	}
	if b.AnnualizedYield == nil {
		return true
	}
	return cmpDecimal(*a.AnnualizedYield, *b.AnnualizedYield) > 0
}

// cmpDecimal compares two plain decimal texts such as "0.1234" or "-0.5" as numbers, without converting them.
func cmpDecimal(a, b string) int {
	an, bn := strings.HasPrefix(a, "-"), strings.HasPrefix(b, "-")
	if an != bn {
		if an {
			return -1
		}
		return 1
	}
	c := cmpMagnitude(strings.TrimPrefix(a, "-"), strings.TrimPrefix(b, "-"))
	if an {
		return -c
	}
	return c
}

func cmpMagnitude(a, b string) int {
	ai, af, _ := strings.Cut(a, ".")
	bi, bf, _ := strings.Cut(b, ".")
	ai, bi = strings.TrimLeft(ai, "0"), strings.TrimLeft(bi, "0")
	if len(ai) != len(bi) {
		if len(ai) > len(bi) {
			return 1
		}
		return -1
	}
	if c := strings.Compare(ai, bi); c != 0 {
		return c
	}
	for len(af) < len(bf) {
		af += "0"
	}
	for len(bf) < len(af) {
		bf += "0"
	}
	return strings.Compare(af, bf)
}

package optioncand

import (
	"math/big"
	"slices"
	"sort"
	"strconv"

	"github.com/andrewrong/optdesk/internal/compute"
)

// The strategy screen of a short put: the numbers are trial values; the delta ceiling is the owner's
// put_delta_max. A row that fails stays in the table with the mark MarkNotInStrategy and one reason mark
// that carries the numbers (delta_out:0.45:0.15-0.3, otm_low:3.2:5-15, otm_high:18:5-15, over_cap:3, no_delta).
const (
	// MarkNotInStrategy marks a row the strategy screen drops.
	MarkNotInStrategy = "not_in_strategy"

	// The reason codes; the mark of a reason is the code, then the numbers after colons.
	ReasonOTMLow   = "otm_low"
	ReasonOTMHigh  = "otm_high"
	ReasonNoDelta  = "no_delta"
	ReasonDeltaOut = "delta_out"
	ReasonOverCap  = "over_cap"

	bandDeltaMin  = "0.15"
	bandOTMMinPct = "5"
	bandOTMMaxPct = "15"
	strategyCap   = 3
	defaultDelta  = "0.3"
)

// screenPuts marks the put rows outside the strategy. The first failing check of a row gives its reason
// (otm_low, otm_high, no_delta, delta_out); of the rows that pass, the best strategyCap by annualized yield
// stay and the others get over_cap. Rows that cannot be sold into (no bid, no open interest, blocked) take
// no place in the cap. The rows are changed in place; none is dropped.
func screenPuts(rows []scored, spot *big.Rat, spotOK bool, p compute.CandidateParams) {
	deltaMax := ratOr(p.PutDeltaMax, defaultDelta)
	var inside []int
	for i := range rows {
		reason, counts := bandReason(&rows[i], spot, spotOK, deltaMax, bandOf(p))
		if reason != "" {
			markOut(&rows[i].row, reason)
			continue
		}
		if counts {
			inside = append(inside, i)
		}
	}
	sort.SliceStable(inside, func(a, b int) bool {
		x, y := rows[inside[a]], rows[inside[b]]
		if c := x.yield.Cmp(y.yield); c != 0 {
			return c > 0
		}
		if x.row.DTE != y.row.DTE {
			return x.row.DTE < y.row.DTE
		}
		if c := x.strike.Cmp(y.strike); c != 0 {
			return c < 0
		}
		return x.row.InstrumentID < y.row.InstrumentID
	})
	for n, i := range inside {
		if n >= strategyCap {
			markOut(&rows[i].row, ReasonOverCap+":"+strconv.Itoa(strategyCap))
		}
	}
}

// bandReason is the reason mark of the first band check the row fails, "" when it passes them. counts is
// true for a passing row that takes a place in the per-company cap.
func bandReason(s *scored, spot *big.Rat, spotOK bool, deltaMax *big.Rat, b band) (reason string, counts bool) {
	if spotOK && spot.Sign() > 0 {
		pct := new(big.Rat).Sub(spot, s.strike)
		pct.Quo(pct, spot)
		pct.Mul(pct, big.NewRat(100, 1))
		span := ":" + b.otmMin + "-" + b.otmMax
		if pct.Cmp(ratOr(b.otmMin, bandOTMMinPct)) < 0 {
			return ReasonOTMLow + ":" + formatTrim(pct) + span, false
		}
		if pct.Cmp(ratOr(b.otmMax, bandOTMMaxPct)) > 0 {
			return ReasonOTMHigh + ":" + formatTrim(pct) + span, false
		}
	}
	delta, ok := parseDec(s.row.Delta)
	if !ok {
		return ReasonNoDelta, false
	}
	abs := new(big.Rat).Abs(delta)
	if abs.Cmp(ratOr(b.deltaMin, bandDeltaMin)) < 0 || abs.Cmp(deltaMax) > 0 {
		return ReasonDeltaOut + ":" + formatTrim(abs) + ":" + b.deltaMin + "-" + formatTrim(deltaMax), false
	}
	return "", sellable(s, b.allowMissingOI)
}

// band is the text of the three band limits, the defaults filled in.
type band struct {
	deltaMin, otmMin, otmMax string
	allowMissingOI           bool
}

func bandOf(p compute.CandidateParams) band {
	pick := func(v, def string) string {
		if _, ok := parseDec(v); ok {
			return v
		}
		return def
	}
	return band{pick(p.BandDeltaMin, bandDeltaMin), pick(p.BandOTMMinPct, bandOTMMinPct), pick(p.BandOTMMaxPct, bandOTMMaxPct), p.AllowMissingOpenInterest}
}

// sellable is true for a row with a bid and open interest that no gate blocks.
func sellable(s *scored, allowMissingOI bool) bool {
	if s.row.Status == "blocked" {
		return false
	}
	if bid, ok := parseDec(s.row.Bid); !ok || bid.Sign() <= 0 {
		return false
	}
	return allowMissingOI || !slices.Contains(s.row.Marks, "no_open_interest")
}

func markOut(c *compute.Candidate, reason string) {
	c.Marks = append(c.Marks, MarkNotInStrategy, reason)
}

// ratOr reads s as a decimal, or def when s is empty or unreadable.
func ratOr(s, def string) *big.Rat {
	if r, ok := parseDec(s); ok {
		return r
	}
	r, _ := parseDec(def)
	return r
}

package optiontier

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// bandFolds is the order of the band codes; a row failing several checks takes the first it fails, and
// over_cap comes last in the Why list.
var bandFolds = []string{
	optiontierapi.FoldNoOpenInterest, optiontierapi.FoldOTMLow, optiontierapi.FoldOTMHigh,
	optiontierapi.FoldNoDelta, optiontierapi.FoldDeltaOut, optiontierapi.FoldOverCap,
}

// stateRank is the order of the companies with nothing shown.
var stateRank = map[string]int{
	optiontierapi.StateOutBand: 0, optiontierapi.StateAboveBuy: 1, optiontierapi.StateBlocked: 2,
	optiontierapi.StateNoQuote: 3, optiontierapi.StateNoBuyPrice: 4,
}

// markNotInStrategy is the stored mark of a row the strategy screen of the candidates job dropped; the reason
// follows as a second mark that starts with one of the fold codes (otm_low:3.2:5-15, delta_out:0.45:0.15-0.3,
// over_cap:3, no_delta). The tier rule judges nothing about the band: it reads these marks.
const markNotInStrategy = "not_in_strategy"

// bandFold is the fold code of a fit or check row the stored marks put outside the strategy, "" when it is
// inside (candidates-by-company.md Decision 5). The open-interest badge comes first; a row marked
// not_in_strategy without a reason it knows is not folded.
func bandFold(s *rowState, _ optiontierapi.Params) string {
	if s.look[badgeNoOpenInterest] || s.look[badgeLowOpenInterest] {
		return optiontierapi.FoldNoOpenInterest
	}
	if !slices.Contains(s.row.Marks, markNotInStrategy) {
		return ""
	}
	for _, m := range s.row.Marks {
		head, _, _ := strings.Cut(m, ":")
		if slices.Contains(bandFolds, head) && head != optiontierapi.FoldNoOpenInterest {
			return head
		}
	}
	return ""
}

// sortByYield orders by YieldPct descending (empty last), then DTE, strike and key ascending.
func sortByYield(rows []*rowState) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if c := descText(a.v.YieldPct, b.v.YieldPct); c != 0 {
			return c < 0
		}
		if c := cmp.Compare(a.row.DTE, b.row.DTE); c != 0 {
			return c < 0
		}
		if c := strikeCmp(a.row.Strike, b.row.Strike); c != 0 {
			return c < 0
		}
		return a.row.Key < b.row.Key
	})
}

// refillOf are the best n over_cap rows, none when n is not positive. The candidates job caps before the page
// hides rows, so the rows it kept may all be gone and the capped ones have to stand in.
func refillOf(capped []*rowState, n int) []*rowState {
	best := slices.Clone(capped)
	sortByYield(best)
	return best[:max(0, min(n, len(best)))]
}

// companyState is the total rule of Decision 3, first match wins.
func companyState(rows []*rowState, shown int) string {
	if shown > 0 {
		return optiontierapi.StateSellable
	}
	grey := map[string]bool{}
	for _, s := range rows {
		if s.v.Tier != tierGrey {
			return optiontierapi.StateOutBand
		}
		grey[s.v.Grey] = true
	}
	switch {
	case grey[greyNoSpot] || grey[greyNoBid]:
		return optiontierapi.StateNoQuote
	}
	return optiontierapi.StateBlocked
}

// buildBlocks builds one block per company from the row states, in the order of Decision 2; never nil.
func buildBlocks(states []*rowState, p optiontierapi.Params) []optiontierapi.CompanyBlock {
	out := []optiontierapi.CompanyBlock{}
	var names []string
	by := map[string][]*rowState{}
	for _, s := range states {
		if _, ok := by[s.row.Company]; !ok {
			names = append(names, s.row.Company)
		}
		by[s.row.Company] = append(by[s.row.Company], s)
	}
	for _, name := range names {
		out = append(out, companyBlock(name, by[name], p))
	}
	sort.SliceStable(out, func(i, j int) bool { return blockBefore(out[i], out[j]) })
	return out
}

func companyBlock(name string, rows []*rowState, p optiontierapi.Params) optiontierapi.CompanyBlock {
	var inBand, greys, folded, capped, outRange []*rowState
	why := map[string]int{}
	for _, s := range rows {
		if s.v.Tier == tierGrey {
			greys = append(greys, s)
			outRange = append(outRange, s)
			why[s.v.Grey]++
			continue
		}
		if code := bandFold(s, p); code != "" {
			folded = append(folded, s)
			why[code]++
			if code == optiontierapi.FoldOverCap {
				capped = append(capped, s)
			} else {
				outRange = append(outRange, s)
			}
			continue
		}
		inBand = append(inBand, s)
	}
	refill := refillOf(capped, p.PerCompany-len(inBand))
	folded = slices.DeleteFunc(folded, func(s *rowState) bool { return slices.Contains(refill, s) })
	why[optiontierapi.FoldOverCap] -= len(refill)
	shown := slices.Concat(inBand, refill)
	sortByYield(shown)
	b := optiontierapi.CompanyBlock{
		Company: name, State: companyState(rows, len(shown)),
		Shown: []string{}, Folded: []string{}, Why: []optiontierapi.GreyCount{},
	}
	for i, s := range shown {
		if i == 0 {
			b.Best = s.v.YieldPct
		}
		if s.v.Tier == tierFits {
			b.NFit++
		} else {
			b.NCheck++
		}
		b.Shown = append(b.Shown, s.row.Key)
	}
	b.NOpen = len(folded)
	sortByYield(greys)
	sortByYield(folded)
	for _, s := range append(greys, folded...) {
		b.Folded = append(b.Folded, s.row.Key)
	}
	for _, code := range append(append([]string{}, greyOrder...), bandFolds...) {
		if why[code] > 0 {
			b.Why = append(b.Why, optiontierapi.GreyCount{Code: code, N: why[code]})
		}
	}
	writeOverview(&b, slices.Concat(capped, inBand), outRange)
	return b
}

// blockGroup: 0 shown rows with a best yield, 1 shown rows without yield, 2 nothing shown.
func blockGroup(b optiontierapi.CompanyBlock) int {
	switch {
	case len(b.Shown) == 0:
		return 2
	case b.Best != "":
		return 0
	}
	return 1
}

func blockBefore(a, b optiontierapi.CompanyBlock) bool {
	ga, gb := blockGroup(a), blockGroup(b)
	if ga != gb {
		return ga < gb
	}
	switch ga {
	case 0:
		if c := descText(a.Best, b.Best); c != 0 {
			return c < 0
		}
	case 2:
		if c := cmp.Compare(stateRank[a.State], stateRank[b.State]); c != 0 {
			return c < 0
		}
	}
	return a.Company < b.Company
}

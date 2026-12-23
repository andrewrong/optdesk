package option_candidates_page

import (
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// The stored marks and badges that say why a fit or check row is folded (optiontierapi.CompanyBlock).
const (
	markNotInStrategy = "not_in_strategy"
	badgeLowOI        = "low_open_interest"
)

// foldCodeOf is the fold reason of one folded row, by the rule the block counts its reasons with: the grey reason
// of a grey row; else the open-interest badge; else the reason the strategy screen stored beside its mark. The
// answer gives only counts per reason, so the page reads the reason of a row from its verdict and marks.
func foldCodeOf(v optiontierapi.Verdict, c store.Candidate) string {
	if _, grey := tierIDOf(v); grey != "" {
		return grey
	}
	if slices.Contains(v.Badges, optiontierapi.FoldNoOpenInterest) || slices.Contains(v.Badges, badgeLowOI) {
		return optiontierapi.FoldNoOpenInterest
	}
	marks, err := parseMarks(c.Marks)
	if err != nil || !slices.Contains(marks, markNotInStrategy) {
		return ""
	}
	for _, m := range marks {
		switch head, _, _ := strings.Cut(m, ":"); head {
		case optiontierapi.FoldOTMLow, optiontierapi.FoldOTMHigh, optiontierapi.FoldNoDelta,
			optiontierapi.FoldDeltaOut, optiontierapi.FoldOverCap:
			return head
		}
	}
	return ""
}

// foldLine is the line of a folded row: the line it already has (a grey row), else its contract, then the reason
// it is folded.
func foldLine(line *string, v optiontierapi.Verdict, c store.Candidate, cur string, p optiontierapi.Params) *string {
	var head string
	if line != nil {
		head = *line
	} else {
		ct := contractOf(c, cur)
		head = ct.Name + " " + ct.Strike + " " + ct.Expiry
	}
	if code := foldCodeOf(v, c); code != "" {
		head += lineSep + foldLabelOf(code, p)
	}
	return &head
}

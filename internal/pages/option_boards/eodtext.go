package option_boards

import (
	"math"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// gapText is shown for a value that is not stored.
const gapText = zhX8

// floatText is the shortest decimal text of a stored value; the value is printed, never parsed. Null, NaN and
// infinity are the gap word.
func floatText(v *float64) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return gapText
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// greekText is the text of a stored Theta, Gamma or Vega at 4 decimals, a negative with U+2212; the value is printed, never parsed. Null, NaN and
// infinity are the gap word.
// owner decision 2026-11-11: 4 decimals; supersedes Decision 8 of docs/design/option-page-builders.md for Theta, Gamma, Vega.
func greekText(v *float64) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return gapText
	}
	t := strconv.FormatFloat(*v, 'f', 4, 64)
	if strings.HasPrefix(t, "-") {
		// "-0.0000": the value rounds to zero at four places, so it carries no sign
		if strings.Trim(t, "-0.") == "" {
			return t[1:]
		}
		return "\u2212" + t[1:]
	}
	return t
}

// eodText is the text of the end-of-day columns the pages show.
type eodText struct {
	Volume, OpenInterest, Theta, Gamma, Vega string
}

// eodTextOf prints the row; a nil row gives the gap word in every field.
func eodTextOf(e *contracts.OptionEod) eodText {
	if e == nil {
		return eodText{gapText, gapText, gapText, gapText, gapText}
	}
	return eodText{
		Volume:       floatText(e.Volume),
		OpenInterest: floatText(e.OpenInterest),
		Theta:        greekText(e.ThetaPerCalendarDay),
		Gamma:        greekText(e.Gamma),
		Vega:         greekText(e.VegaPerVolPoint),
	}
}

// eodTextFor prints the row of an instrument id from the map of loadEod.
func eodTextFor(m map[int]contracts.OptionEod, instrumentID int) eodText {
	if e, ok := m[instrumentID]; ok {
		return eodTextOf(&e)
	}
	return eodTextOf(nil)
}

package macro_page

import (
	"math"
	"strings"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

func seriesText(series string) string {
	switch series {
	case ls.SOFR:
		return zhSeriesSOFR
	case ls.IORB:
		return zhSeriesIORB
	case ls.DFF:
		return zhSeriesDFF
	case ls.DFEDTARU:
		return zhSeriesTarget
	case ls.RPONTTLD:
		return zhSeriesSRF
	case ls.RRPONTSYD:
		return zhSeriesRRP
	case ls.SpreadName:
		return zhSeriesSpread
	}
	return series
}

// evidenceRuleText is the Chinese rule name of a detail line: the summary table plus the two rules the summary
// words in its own way.
func evidenceRuleText(id string) string {
	switch id {
	case "srf_used":
		return zhRuleSrfUsed
	case "calendar_seasonal":
		return zhRuleSeasonal
	}
	if t := ruleText(id); t != "" {
		return t
	}
	return id
}

// usdText writes whole USD with a unit that never rounds a non-zero amount to zero: wan-yi, yi, then wan.
func usdText(v float64) string {
	switch {
	case v >= 1e12:
		return fixed(v/1e12, 2) + zhWanYiUSD
	case v >= 1e8:
		return fixed(math.Round(v/1e8), 0) + zhYiUSD
	}
	return fixed(math.Round(v/1e4), 0) + zhWanUSD
}

// unitValue formats an evidence number by the unit of its series; a value that is not a number stays as it is.
func unitValue(series, s string) string {
	v, ok := parse(s)
	if !ok {
		return s
	}
	switch series {
	case ls.RPONTTLD, ls.RRPONTSYD:
		return usdText(v)
	case ls.SpreadName:
		return s + "bp"
	case ls.SOFR, ls.IORB, ls.DFF, ls.DFEDTARU:
		return strings.TrimSpace(s) + "%"
	}
	return s
}

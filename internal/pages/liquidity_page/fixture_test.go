package liquidity_page

import (
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The fixture is a synthetic stand-in for the stored history since 2000, with hand-picked last values:
// reserves 3042910000000 (2026-12-09) and 2919473000000 (2026-12-16), SOFR 4.18 and IORB 4.15 on 2026-12-16,
// a quarter-end spike of 15 bp on 2026-09-30, bank assets known to 2026-12-02 only.
const (
	fxDay      = "2026-12-17"
	fxWed      = "2026-12-16"
	fxPrevWed  = "2026-12-09"
	fxRatioDay = "2026-12-02"
)

func fxDays(from, to string, step func(time.Time) bool) []string {
	var out []string
	end := date(to).Time
	for d := date(from).Time; !d.After(end); d = d.AddDate(0, 0, 1) {
		if step(d) {
			out = append(out, d.Format(dayLayout))
		}
	}
	return out
}

func isWed(d time.Time) bool { return d.Weekday() == time.Wednesday }
func isBiz(d time.Time) bool { return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday }

type fxSeries struct {
	id   string
	unit contracts.SeriesUnit
	days []string
	val  func(i int, day string) float64
}

func fixtureReader() fakeReader {
	const usd, pct, idx contracts.SeriesUnit = "ccy_amount", "percent", "index_points"
	wed := fxDays("2002-12-18", fxWed, isWed)
	biz2000 := fxDays("2000-01-03", fxWed, isBiz)
	last := func(day, a string, x, y float64) float64 {
		if day == a {
			return x
		}
		return y
	}
	list := []fxSeries{
		{"WRBWFRBL", usd, wed, func(i int, d string) float64 {
			switch d {
			case fxPrevWed:
				return 3042910000000
			case fxWed:
				return 2919473000000
			case fxRatioDay:
				return 3000000000000
			}
			return 2.0e12 + 1e9*float64(i%7)*10
		}},
		{"WALCL", usd, wed, func(int, string) float64 { return 6.6e12 }},
		{"WDTGAL", usd, wed, func(_ int, d string) float64 { return last(d, fxWed, 0.9e12, 0.8e12) }},
		{"WLRRAL", usd, wed, func(int, string) float64 { return 0.4e12 }},
		{"WLRRAFOIAL", usd, wed, func(int, string) float64 { return 0.33e12 }},
		{"WLFN", usd, fxDays("2002-12-18", fxWed, isWed), func(int, string) float64 { return 2.4e12 }},
		{"TLAACBW027SBOG", usd, fxDays("2002-12-18", fxRatioDay, isWed), func(_ int, d string) float64 {
			return last(d, fxRatioDay, 26283139800000, 2.6e13)
		}},
		{"RRPONTSYD", usd, fxDays("2003-01-01", fxWed, isBiz), func(int, string) float64 { return 1e11 }},
		{"SOFR", pct, fxDays("2018-04-03", fxWed, isBiz), func(i int, d string) float64 {
			switch d {
			case fxWed:
				return 4.18
			case "2026-09-30":
				return 4.30
			}
			return 4.15 + 0.01*float64(i%3)
		}},
		{"IORB", pct, fxDays("2021-07-29", fxWed, isBiz), func(int, string) float64 { return 4.15 }},
		{"RPONTTLD", usd, fxDays("2021-07-29", fxWed, isBiz), func(_ int, d string) float64 {
			return last(d, fxWed, 1e6, 0)
		}},
		{"BAMLH0A0HYM2", pct, fxDays("2023-12-01", fxWed, isBiz), func(i int, d string) float64 {
			return last(d, fxWed, 3.12, 3.0+0.001*float64(i%50))
		}},
		{"BAA10Y", pct, biz2000, func(i int, _ string) float64 { return 2 + float64(i%100)/100 }},
		{"NFCI", idx, fxDays("2020-01-01", fxWed, isWed), func(_ int, d string) float64 { return last(d, fxWed, -0.5, -0.48) }},
		{"STLFSI4", idx, fxDays("2020-01-01", fxWed, isWed), func(int, string) float64 { return 0.25 }},
		{"VIXCLS", idx, biz2000, func(i int, _ string) float64 { return 15 + float64(i%30) }},
	}
	r := fakeReader{}
	for _, s := range list {
		for i, d := range s.days {
			r[s.id] = append(r[s.id], pt(s.id, d, d, s.val(i, d), s.unit, "present"))
		}
	}
	return r
}

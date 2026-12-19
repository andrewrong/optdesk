package liquidity_page

import (
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

type indicatorJSON struct {
	Name   string         `json:"name"`
	Code   string         `json:"code"`
	Value  string         `json:"value"`
	Day    *contracts.Day `json:"day"`
	Change string         `json:"change,omitempty"`
	Spark  []dayPoint     `json:"spark"`
}

// dailyBack is how many observations a daily series looks back for its change.
const dailyBack = 5

type indicatorSpec struct {
	id, name string
	daily    bool
	show     func(float64) string
}

func idx2(v float64) string { return fmt.Sprintf("%.2f", v) }

// withSign shows a change with its sign by the format of the value. The sign is decided after rounding to
// the display precision: a change that shows as zero carries no sign.
func withSign(show func(float64) string, d float64) string {
	shown := show(d)
	if !strings.ContainsAny(shown, "123456789") {
		return show(0)
	}
	if d > 0 {
		return "+" + shown
	}
	return shown
}

// indicatorSpecs lists the rows of the table in their fixed order: the series of the page, then the two
// weekly re-estimated indices.
func indicatorSpecs() []indicatorSpec {
	return []indicatorSpec{
		{"WRBWFRBL", zhIndName1, false, yi}, {"WALCL", zhIndName2, false, yi}, {"WDTGAL", zhIndName3, false, yi},
		{"WLRRAL", zhIndName4, false, yi}, {"WLRRAFOIAL", zhIndName5, false, yi}, {"WLFN", zhIndName6, false, yi},
		{"TLAACBW027SBOG", zhIndName7, false, yi}, {"RRPONTSYD", zhIndName8, true, yi},
		{"SOFR", zhIndName9, true, pct2}, {"IORB", zhIndName10, true, pct2}, {"RPONTTLD", zhIndName11, true, yi},
		{"BAMLH0A0HYM2", zhIndName12, true, pct2}, {"BAA10Y", zhIndName13, true, pct2},
		{"VIXCLS", zhIndName14, true, idx2}, {"NFCI", zhIndName15, false, idx2}, {"STLFSI4", zhIndName16, false, idx2},
	}
}

func (b *build) indicators() []indicatorJSON {
	var out []indicatorJSON
	for _, sp := range indicatorSpecs() {
		out = append(out, b.indicator(sp))
	}
	return out
}

func (b *build) indicator(sp indicatorSpec) indicatorJSON {
	row := indicatorJSON{Name: sp.name, Code: sp.id, Value: noData, Spark: []dayPoint{}}
	s := b.data[sp.id]
	p, ok := lastPoint(s)
	if !ok {
		return row
	}
	d := p.Day
	row.Value, row.Day, row.Spark = sp.show(p.Value), &d, b.spark(s)
	row.Change = indicatorChange(sp, s)
	return row
}

// indicatorChange is the change of the last value against five observation days back (daily series) or the
// previous value (weekly series); empty when the series is too short.
func indicatorChange(sp indicatorSpec, s compute.Series) string {
	back, basis := 1, zhIndBasisWeekly
	if sp.daily {
		back, basis = dailyBack, zhIndBasisDaily
	}
	n := len(s)
	if n <= back {
		return ""
	}
	return fmt.Sprintf(zhIndChange, withSign(sp.show, s[n-1].Value-s[n-1-back].Value), basis)
}

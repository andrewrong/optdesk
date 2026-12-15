package structures_page

import (
	"regexp"
	"testing"
)

var hanRe = regexp.MustCompile(`\p{Han}`)

// covers: A1
func TestKindLabelsEnglishOnly(t *testing.T) {
	t.Parallel()
	labels := map[string]string{
		"sideShortPut": sideShortPut, "sideLongPut": sideLongPut,
		"sideShortCall": sideShortCall, "sideLongCall": sideLongCall, "sideOther": sideOther,
		"kindPutSpread": kindPutSpread, "kindCallSpread": kindCallSpread,
		"kindPutDebitSpread": kindPutDebitSpread, "kindCallDebitSpread": kindCallDebitSpread,
		"kindCalendarSpread": kindCalendarSpread, "kindDiagonalSpread": kindDiagonalSpread,
		"kindLongStraddle": kindLongStraddle, "kindShortStraddle": kindShortStraddle,
		"kindLongStrangle": kindLongStrangle, "kindShortStrangle": kindShortStrangle,
		"kindIronCondor": kindIronCondor, "kindReverseIronCondor": kindReverseIronCondor,
		"kindCollar": kindCollar, "kindCoveredCall": kindCoveredCall, "kindOther": kindOther,
		"kindShortPut": kindShortPut, "kindNakedCall": kindNakedCall,
		"kindLongPut": kindLongPut, "kindLongCall": kindLongCall,
	}
	for name, v := range labels {
		if hanRe.MatchString(v) {
			t.Errorf("%s = %q contains Chinese", name, v)
		}
	}
}

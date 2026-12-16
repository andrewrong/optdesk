package structures_page

import (
	"context"
	"regexp"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/spreadlegsapi"
)

var longDecimal = regexp.MustCompile(`[0-9]\.[0-9]{3,}`)

// longTexts collects every string of a decoded page that shows more than 2 decimals.
func longTexts(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		if longDecimal.MatchString(x) {
			*out = append(*out, x)
		}
	case []any:
		for _, e := range x {
			longTexts(e, out)
		}
	case map[string]any:
		for _, e := range x {
			longTexts(e, out)
		}
	}
}

func TestStructuresDecimals(t *testing.T) {
	t.Parallel()
	res := readResult(t, "list_ok")
	r := newRig(res)
	r.cfg.Spreads = func() spreadlegsapi.SpreadFigure {
		return spyFigure{in: new(spreadlegsapi.SpreadIn), rows: []spreadlegsapi.SpreadFigures{
			{ID: res.Structures[0].ID, Expiry: "2026-12-18", DaysToExpiry: 30, NetCredit: fv("100.00"), BreakEvens: []string{"94.0000"}},
		}}
	}
	pages := map[string][]byte{"list": r.build(t, "main"), "spreads": r.buildSpreadsPage(t, "main")}
	for _, s := range res.Structures {
		b, err := buildDetail(context.Background(), r.cfg, "main", s.ID, testDay, testAt)
		if err != nil {
			continue
		}
		pages["detail "+s.ID] = b
	}
	for name, b := range pages {
		// covers: A3
		var long []string
		longTexts(decode(t, b), &long)
		if len(long) > 0 {
			t.Errorf("%s: texts with more than 2 decimals: %q", name, long)
		}
	}
}

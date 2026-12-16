package option_candidates_page

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optionevidenceapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// belowByStrike answers every row with a below-buy figure that names its strike.
func belowByStrike() *fakeEval {
	return &fakeEval{fn: func(r optionevidenceapi.Row) (optionevidenceapi.Evidence, error) {
		e := fullEvidence()
		e.BelowBuy = map[string]string{"95.00": "1.11", "85.00": "2.22"}[r.Strike]
		return e, nil
	}}
}

// covers: A1
func TestEvidenceFollowsRowAfterDistanceFilter(t *testing.T) {
	t.Parallel()
	// spot 100, buy 80: the distance rule hides strike 95.00 and keeps 85.00.
	rows := usPuts("100", "80", "95.00", "85.00")
	p := buildOut(t, withRule(evConfig(rows, belowByStrike())), nil)
	main := p.Groups[0].Main
	if main == nil || len(main.Rows) != 1 {
		t.Fatalf("main = %+v, want one visible row", main)
	}
	if got := main.Rows[0].Cells["below_buy"].Text; !strings.Contains(got, "2.22") {
		t.Errorf("below_buy of the 85.00 row = %q, want the evidence of its own contract", got)
	}
}

// covers: A2
func TestEvidenceMissingRowIsGap(t *testing.T) {
	t.Parallel()
	// Evidence is made for the 95.00 row only; the 85.00 row is first in the table and has none.
	has := tierPut(1, "ok", "95.00", "0.42")
	has.Spot, has.BuyPrice = new("100"), new("80")
	lacks := tierPut(2, "ok", "85.00", "0.42")
	lacks.Spot, lacks.BuyPrice = new("100"), new("80")
	in := evidenceInputs{eval: belowByStrike(), currency: currencyUSD}
	set, err := evidenceOf(context.Background(), in, nil, "2026-11-09", rateRead{}, []store.Candidate{has})
	if err != nil {
		t.Fatal(err)
	}
	g := buildGroup(groupSpecs[0], "2026-11-09", "2026-11-09", []store.Candidate{lacks, has}, nil, rateRead{}, set)
	rows := g.Main.Rows
	if c, ok := rows[0].Cells["below_buy"].(gap); !ok || c.Reason != "no_reader" {
		t.Errorf("below_buy of the row without evidence = %+v, want gap no_reader", rows[0].Cells["below_buy"])
	}
	if vc := asValue(t, rows[1].Cells["below_buy"]); !strings.Contains(vc.Text, "1.11") {
		t.Errorf("below_buy of the row with evidence = %+v", vc)
	}
}

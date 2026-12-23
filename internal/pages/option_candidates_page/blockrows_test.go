package option_candidates_page

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// sentRow is a row of a tier as the page sends it (schema version 2), with the tier it sits in.
type sentRow struct {
	ID        string        `json:"id"`
	Contract  *contractView `json:"contract"`
	Margin    *pairView     `json:"margin"`
	BelowSpot *pairView     `json:"below_spot"`
	Premium   *pairView     `json:"premium"`
	Line      *string       `json:"line"`
	Tier      *tierBadge    `json:"tier"`
	in        string
}

// wideBlockPage builds the page of blockScenario with a shown row (1) and a folded row (9) in the wide-spread
// tier and folds for the open interest (8), the cap (2) and the delta band (9). It returns the rows as sent, by
// id, the blocks and the row keys in the order of the scenario.
func wideBlockPage(t *testing.T) (map[string]sentRow, []blockView, []string) {
	t.Helper()
	var keys []string
	c, _ := blockScenarioWith(func(rows []store.Candidate, vs []optiontierapi.Verdict) {
		rows[1].Marks = `["wide_spread_limit"]`
		rows[2].Marks = `["not_in_strategy","over_cap:3"]`
		rows[9].Marks = `["wide_spread_limit","not_in_strategy","delta_out:0.45:0.15-0.3"]`
		vs[8] = checkVerdict(keyOf(rows, 8), "no_open_interest")
		for i := range rows {
			keys = append(keys, keyOf(rows, i))
		}
	})
	raw, err := Build(context.Background(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if err := pageSchema(t).Validate(doc); err != nil {
		t.Errorf("the page breaks its schema: %v", err)
	}
	var page struct {
		Tiers struct {
			Tiers []struct {
				ID   string    `json:"id"`
				Rows []sentRow `json:"rows"`
			} `json:"tiers"`
			ByCompany struct {
				Blocks []blockView `json:"blocks"`
			} `json:"by_company"`
		} `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	rows := map[string]sentRow{}
	for _, tv := range page.Tiers.Tiers {
		for _, r := range tv.Rows {
			r.in = tv.ID
			rows[r.ID] = r
		}
	}
	return rows, page.Tiers.ByCompany.Blocks, keys
}

// covers: A1
func TestBlockRowCarriesContainingTier(t *testing.T) {
	t.Parallel()
	rows, _, keys := wideBlockPage(t)
	r := rows[keys[1]]
	if r.in != "wide_spread_limit" {
		t.Fatalf("row sits in tier %q", r.in)
	}
	if want := (tierBadge{ID: "wide_spread_limit", Word: "价差宽·需挂单", Glyph: "!"}); r.Tier == nil || *r.Tier != want {
		t.Errorf("tier = %+v, want %+v", r.Tier, want)
	}
	if r.Contract == nil || r.Margin == nil || r.BelowSpot == nil || r.Premium == nil {
		t.Errorf("row lacks cells: %+v", r)
	}
}

// covers: A2
func TestFoldedRowsCarryLine(t *testing.T) {
	t.Parallel()
	rows, blocks, keys := wideBlockPage(t)
	tests := []struct {
		name, contract, reason string
		row                    int
	}{
		{"over the cap", "AAA $90.00 ", "超出每家 3 个", 2},
		{"delta out of band in the wide tier", "CCC $44.00 ", "Delta 不在 0.15 到 0.30", 9},
		{"open interest", "CCC $48.00 ", "持仓量没有或太低", 8},
		{"in the money", "AAA $100.00 ", "价内", 3},
		{"no buy price", "DDD $40.00 ", "没有买入价", 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			line := deref(rows[keys[tt.row]].Line)
			if !strings.HasPrefix(line, tt.contract) || !strings.Contains(line, tt.reason) {
				t.Errorf("line = %q, want the contract %q and the reason %q", line, tt.contract, tt.reason)
			}
		})
	}
	for _, b := range blocks {
		if b.Folded == nil {
			continue
		}
		for _, id := range b.Folded.RowIDs {
			if deref(rows[id].Line) == "" {
				t.Errorf("block %s: folded row %s has no line", b.Company, id)
			}
		}
	}
}

// covers: A4
func TestEveryBlockRowHasCells(t *testing.T) {
	t.Parallel()
	rows, blocks, _ := wideBlockPage(t)
	for _, b := range blocks {
		for _, id := range b.RowIDs {
			r, ok := rows[id]
			if !ok || r.Contract == nil || r.Contract.Strike == "" || r.Margin == nil || r.BelowSpot == nil ||
				r.Premium == nil || r.Tier == nil {
				t.Errorf("block %s: the web cannot draw row %s: %+v", b.Company, id, r)
			}
		}
		if b.Folded == nil {
			continue
		}
		for _, id := range b.Folded.RowIDs {
			if deref(rows[id].Line) == "" {
				t.Errorf("block %s: the web draws folded row %s empty", b.Company, id)
			}
		}
	}
}

package option_candidates_page

import (
	"context"
	"fmt"
	"strconv"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/compute/optionfigapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// lookbackDays is how many days before the build day a kind is searched for rows (Decision 3).
const lookbackDays = 7

const (
	kindShortPut      = "short_put"
	kindCoveredCall   = "covered_call"
	kindHeldCallGuard = "held_call_guard"
)

type groupSpec struct {
	kind     string
	main     []colDef
	currency string // "" for the US groups, "JPY" for the yen group
}

// groupSpecs are the groups in page order with the columns of the main table (Decision 5).
var groupSpecs = []groupSpec{
	{kind: kindShortPut, main: []colDef{colRank, colCompany, colExpiry, colDTE, colStrike, colBid, colYield, colExcess, colBreakEven,
		colDelta, colIV, colITM, colMarks, colFit, colEarnings}},
	{kind: kindCoveredCall, main: []colDef{colRank, colCompany, colAlias, colExpiry, colDTE, colStrike, colBid, colYield,
		colBreakEven, colDelta, colIV, colExtrinsic, colMarks, colEarnings, colExDate, colExAmount}},
	{kind: kindHeldCallGuard, main: []colDef{colCompany, colAlias, colExpiry, colStrike, colExtrinsic, colExDate, colExAmount,
		colStatus, colGuard}},
}

type counts struct {
	Ok      int `json:"ok"`
	Blocked int `json:"blocked"`
	Unknown int `json:"unknown"`
}

type row struct {
	ID      string         `json:"id"`
	Cells   map[string]any `json:"cells"`
	Reasons []reason       `json:"reasons"`
}

type table struct {
	Columns []column `json:"columns"`
	Rows    []row    `json:"rows"`
}

type group struct {
	Kind   string  `json:"kind"`
	Title  string  `json:"title"`
	Day    *string `json:"day"`
	Stale  bool    `json:"stale"`
	Counts counts  `json:"counts"`
	Main   *table  `json:"main"`
	Other  *table  `json:"other"`
	// OtherSummary is the size and reasons of all the not-passed rows, of which Other shows a few (optional).
	OtherSummary *otherSummary `json:"other_summary,omitempty"`
	Gap          *gap          `json:"gap"`
	// The yen group only (candidates-jp.md Decisions 12, 22): absent from the US groups.
	Currency    *string      `json:"currency,omitempty"`
	Note        *string      `json:"note,omitempty"`
	LimitCounts []limitCount `json:"limit_counts,omitempty"`
	// NameOutcomes is the yen group only: each watch-list name with no candidate row (sellput-jp-outcomes.md).
	NameOutcomes []nameOutcome `json:"name_outcomes,omitempty"`
}

func gapGroup(s groupSpec, g gap) group {
	out := group{Kind: s.kind, Title: groupTitleOf(s), Gap: &g}
	if s.currency != "" {
		cur, note := s.currency, jpGroupNoteZh
		out.Currency, out.Note = &cur, &note
	}
	return out
}

// readKind reads the rows of kind and currency of the build day and, when there are none, of each earlier day
// up to lookbackDays back; it returns the first day that has rows. An empty currency reads the legacy
// reader (the US rows), JPY reads the per-currency reader. A store error is returned.
func readKind(ctx context.Context, c Config, kind, currency string, day contracts.Day) (contracts.Day, []store.Candidate, error) {
	for i := 0; i <= lookbackDays; i++ {
		d, err := daysBack(day, i)
		if err != nil {
			return "", nil, fmt.Errorf("option_candidates_page: bad day %q: %w", day, err)
		}
		rows, err := readDay(ctx, c, d, kind, currency)
		if err != nil {
			return "", nil, fmt.Errorf("option_candidates_page: read %s: %w", kind, err)
		}
		if len(rows) > 0 {
			return d, rows, nil
		}
	}
	return "", nil, nil
}

func readDay(ctx context.Context, c Config, day contracts.Day, kind, currency string) ([]store.Candidate, error) {
	if currency == "" {
		return c.Candidates.Candidates(ctx, day, kind)
	}
	rows, err := c.CandCur.CandidatesIn(ctx, day, kind, currency)
	out := make([]store.Candidate, len(rows))
	for i, r := range rows {
		out[i] = r.Candidate
	}
	return out, err
}

// buildGroup splits the rows of one group in their stored order: ok rows to the main table, the
// others to the second table with their reasons. A group day before the build day is stale.
func buildGroup(spec groupSpec, groupDay, buildDay contracts.Day, rows []store.Candidate, figs optionfigapi.OptionFigures,
	rate rateRead, ev evidenceSet) group {
	g := group{Kind: spec.kind, Title: groupTitleOf(spec), Stale: groupDay < buildDay}
	d := string(groupDay)
	g.Day = &d
	if spec.currency != "" {
		cur, note := spec.currency, jpGroupNoteZh
		g.Currency, g.Note = &cur, &note
		g.LimitCounts = limitCountsOf(rows)
	}
	var main, other []store.Candidate
	for _, c := range rows {
		switch c.Status {
		case "ok":
			g.Counts.Ok++
			main = append(main, c)
		case "blocked":
			g.Counts.Blocked++
			other = append(other, c)
		default:
			g.Counts.Unknown++
			other = append(other, c)
		}
	}
	if len(main) > 0 {
		g.Main = buildTable(bindFigures(spec, groupDay, main, figs, rate, ev), spec.kind, main, g.Stale, false)
	}
	shown, sum := cappedOther(other)
	g.OtherSummary = sum
	if len(shown) > 0 {
		g.Other = buildTable(otherColumns, spec.kind, shown, g.Stale, true)
	}
	return g
}

// bindFigures gives the figure columns of a short-put group their cells: one Put per ok row, read by
// the row's position. The static columns are returned as they are.
func bindFigures(spec groupSpec, groupDay contracts.Day, main []store.Candidate, figs optionfigapi.OptionFigures, rate rateRead, ev evidenceSet) []colDef {
	var res []optionfigapi.PutFigures
	if spec.kind == kindShortPut && spec.currency == "" {
		res = putFigures(figs, rate, groupDay, main)
	}
	defs := make([]colDef, len(spec.main), len(spec.main)+8)
	copy(defs, spec.main)
	if spec.currency == currencyJPY {
		defs = yenColumns(defs)
	}
	if spec.kind == kindShortPut {
		defs = append(defs, evidenceCols(ev)...)
	}
	for i, d := range defs {
		if spec.currency != "" {
			break // the yen figures are the gap "not computed" of yenColumns
		}
		switch d.ID {
		case itmID:
			defs[i].cellAt = figureCell(res, itmFigure)
		case excessID:
			defs[i].cellAt = figureCell(res, excessFigure)
		}
	}
	return defs
}

func buildTable(defs []colDef, kind string, rows []store.Candidate, stale, withReasons bool) *table {
	t := &table{Columns: make([]column, len(defs)), Rows: make([]row, len(rows))}
	for i, d := range defs {
		t.Columns[i] = d.column
	}
	for i, c := range rows {
		r := row{ID: "cand-" + kind + "-" + strconv.Itoa(c.InstrumentID) + "-" + strconv.Itoa(i), Cells: map[string]any{}, Reasons: []reason{}}
		for j, d := range defs {
			var cell any
			if d.cellAt != nil {
				cell = d.cellAt(i, c)
			} else {
				cell = d.cell(c)
			}
			if vc, ok := cell.(valueCell); ok && j == 0 && stale {
				vc.Badges = append(vc.Badges, staleBadge)
				cell = vc
			}
			r.Cells[d.ID] = cell
		}
		if withReasons {
			if gates, err := shared.ParseGates(c.Gates); err == nil {
				r.Reasons = reasonsOf(gates)
			}
		}
		t.Rows[i] = r
	}
	return t
}

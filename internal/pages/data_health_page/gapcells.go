package data_health_page

import (
	"context"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

const maxMissingKeys = 20

// GapView is the store's answer to "what is missing": the page reads it for the datasets that have a contract and
// shows no ledger mark for them. ok is false for a dataset without a contract, which keeps the ledger cells.
type GapView interface {
	Dataset(ctx context.Context, dataset string, from, to completeness.ObservationDay) (gapview.Result, bool, error)
}

// gapCells rebuilds the cells of a dataset from the store: keys are the expected keys of the day, a pending or
// overdue gap is missing, an abandoned one (source_absent evidence past the lag) is no_value, the rest is ok.
// It returns the days that hold an overdue gap and the data date the store holds. ok is false when the dataset has no contract.
func gapCells(ctx context.Context, in Input, dataset string, cells []Cell) (overdue map[contracts.Day]bool, dataDate contracts.Day, ok bool, err error) {
	if in.Gaps == nil || len(cells) == 0 {
		return nil, "", false, nil
	}
	res, ok, err := in.Gaps.Dataset(ctx, dataset, completeness.ObservationDay(cells[0].Day), completeness.ObservationDay(in.Today))
	if err != nil || !ok {
		return nil, "", false, err
	}
	overdue = map[contracts.Day]bool{}
	expected := map[contracts.Day]int{}
	for _, k := range res.Expected {
		expected[contracts.Day(k.Day)]++
	}
	gaps := map[contracts.Day][]completeness.Gap{}
	for _, g := range res.Gaps {
		gaps[contracts.Day(g.Key.Day)] = append(gaps[contracts.Day(g.Key.Day)], g)
	}
	for i := range cells {
		c := &cells[i]
		*c = gapCell(c.Day, expected[c.Day], gaps[c.Day])
		if c.Missing > 0 && hasState(gaps[c.Day], completeness.GapOverdue) {
			overdue[c.Day] = true
		}
	}
	return overdue, contracts.Day(res.DataDate), true, nil
}

func hasState(gs []completeness.Gap, s completeness.GapState) bool {
	return slices.ContainsFunc(gs, func(g completeness.Gap) bool { return g.State == s })
}

func gapCell(day contracts.Day, keys int, gaps []completeness.Gap) Cell {
	c := Cell{Day: day, Keys: keys, MissingKeys: []string{}, Repair: RepairNone}
	for _, g := range gaps {
		if g.State == completeness.GapAbandoned {
			c.NoValue++
			continue
		}
		c.Missing++
		if len(c.MissingKeys) < maxMissingKeys {
			c.MissingKeys = append(c.MissingKeys, g.Key.Subject)
		}
	}
	c.OK = keys - c.Missing - c.NoValue
	c.State = string(coverage.StateOK)
	switch {
	case c.Missing > 0:
		c.State = string(coverage.StateMissing)
	case c.NoValue > 0:
		c.State = string(coverage.StateNoValue)
	}
	return c
}

// sayOverdue words the cells that hold a key past its lag with no proof of absence, so the page shows the key is
// backing off and not given up. A reason that Apply already gave stays.
func sayOverdue(cells []Cell, overdue map[contracts.Day]bool) {
	for i := range cells {
		if overdue[cells[i].Day] && cells[i].WhyText == "" {
			cells[i].WhyText = zhOverdueText
		}
	}
}

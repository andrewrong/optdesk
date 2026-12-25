package strategyresultpg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

var _ candidaterange.ResultReader = (*resultStore)(nil)

// runDaysSQL is the newest run of each day of the range: the run newestRun picks of a day's rows.
const runDaysSQL = `SELECT DISTINCT ON (session_day) session_day, run_id FROM rd.strategy_result_r1 ` +
	`WHERE session_day BETWEEN $1 AND $2 AND strategy = $3 ` +
	`ORDER BY session_day, computed_at DESC, run_id COLLATE "C" DESC`

// runRowsSQL reads the rows of some underlyings written by the runs given as two arrays, day and run id.
const runRowsSQL = `SELECT ` + columns + ` FROM rd.strategy_result_r1 WHERE strategy = $1 AND underlying_id = ANY($2) ` +
	`AND (session_day, run_id) IN (SELECT * FROM unnest($3::date[], $4::text[]))`

// ResultsRange reads the newest run of each day, then the rows of the underlyings of those runs. A bad day or an
// empty strategy is a Permanent error.
func (s *resultStore) ResultsRange(ctx context.Context, from, to contracts.Day, strategy string,
	underlyings []int) ([]contracts.Day, []strategyresult.Row, error) {
	first, err := parseDay(from)
	if err != nil {
		return nil, nil, err
	}
	last, err := parseDay(to)
	if err != nil {
		return nil, nil, err
	}
	if strategy == "" {
		return nil, nil, permanent(errors.New("strategyresultpg: empty strategy"))
	}
	var days []contracts.Day
	var runDays []time.Time
	var runs []string
	err = s.db.Select(ctx, runDaysSQL, []any{first, last, strategy}, func(sc scanner) error {
		var day time.Time
		var run string
		if err := sc.Scan(&day, &run); err != nil {
			return err
		}
		days = append(days, contracts.Day(day.Format(time.DateOnly)))
		runDays, runs = append(runDays, day), append(runs, run)
		return nil
	})
	if err != nil {
		return nil, nil, retryable(fmt.Errorf("strategyresultpg: select runs: %w", err))
	}
	if len(days) == 0 {
		return nil, nil, nil
	}
	var rows []strategyresult.Row
	err = s.db.Select(ctx, runRowsSQL, []any{strategy, underlyings, runDays, runs}, func(sc scanner) error {
		r, err := scanRow(sc)
		rows = append(rows, r)
		return err
	})
	if err != nil {
		return nil, nil, retryable(fmt.Errorf("strategyresultpg: select range: %w", err))
	}
	return days, rows, nil
}

type rangeReader struct {
	candidaterange.Reader // the old rows
	res                   candidaterange.ResultReader
}

// NewRangeReader is NewCandidateReader over a range: the short puts of a day with a result run come from the
// results, every other row from old. A failure of the result reader is returned, not hidden behind old.
func NewRangeReader(res candidaterange.ResultReader, old candidaterange.Reader) candidaterange.Reader {
	return &rangeReader{Reader: old, res: res}
}

func (r *rangeReader) CandidatesRange(ctx context.Context, from, to contracts.Day, kinds []string,
	underlyings []int) ([]store.Candidate, error) {
	if len(underlyings) == 0 {
		return nil, nil
	}
	var days []contracts.Day
	var results []strategyresult.Row
	var err error
	if slices.Contains(kinds, shortPut) {
		if days, results, err = r.res.ResultsRange(ctx, from, to, shortPut, underlyings); err != nil {
			return nil, err
		}
	}
	rows, err := r.Reader.CandidatesRange(ctx, from, to, kinds, underlyings)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(c store.Candidate) bool {
		return c.Kind == shortPut && slices.Contains(days, c.SessionDay)
	})
	sortRows(results)
	fresh, err := candidatesOf(results)
	if err != nil {
		return nil, err
	}
	rows = append(rows, fresh...)
	// Stable, so the rows of one day and kind keep the order of their table.
	slices.SortStableFunc(rows, func(a, b store.Candidate) int {
		return cmp.Or(cmp.Compare(b.SessionDay, a.SessionDay),
			cmp.Compare(slices.Index(kinds, a.Kind), slices.Index(kinds, b.Kind)))
	})
	return rows, nil
}

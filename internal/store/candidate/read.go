package candidate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// selectSQL reads the rows of one day and one kind through the view, ranked rows first, each with its currency as
// the last column: the currency of the row, trimmed, else the currency of its option instrument in master, else
// empty. The currency filter is applied in Go so that the rows without a currency can be counted and logged.
var selectSQL = `SELECT ` + prefixed("c.", columns) + `, COALESCE(NULLIF(btrim(c.currency), ''), NULLIF(btrim(i.currency), ''), '') ` +
	`FROM rd.option_candidate_r1 c LEFT JOIN rd.instrument_r1 i ON i.instrument_id = c.instrument_id ` +
	`WHERE c.session_day = $1 AND c.kind = $2 ORDER BY c.rank ASC NULLS LAST, c.instrument_id, c.alias, c.run_id`

// prefixed puts a table alias before each name of a comma separated column list.
func prefixed(alias, list string) string {
	parts := strings.Split(list, ",")
	for i, p := range parts {
		parts[i] = alias + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

// Candidates returns the rows of one kind of one day written by the newest run of that day (the latest
// computed_at), ranked rows first; none gives an empty slice. A zero or bad day or an unknown kind is an error.
// Only the rows in USD are read here (see CandidatesIn for the others); a row whose currency cannot be derived is
// left out and counted in a warning.
func (s *Store) Candidates(ctx context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	all, err := s.readCurrency(ctx, day, kind, "USD")
	if err != nil {
		return nil, err
	}
	return newestRun(all), nil
}

// readCurrency returns the rows of the day and kind, every run, whose derived currency is currency. A row with no
// derived currency is never returned; the number of such rows is logged as a warning. The query returns every run
// of the day and the newest is picked by the caller: a day holds a few hundred rows a run.
func (s *Store) readCurrency(ctx context.Context, day contracts.Day, kind, currency string) ([]store.Candidate, error) {
	d, err := parseDay(day)
	if err != nil {
		return nil, err
	}
	if !validKind(kind) {
		return nil, permanent(fmt.Errorf("candidate: unknown kind %q", kind))
	}
	var all []store.Candidate
	excluded := 0
	err = s.db.Select(ctx, selectSQL, []any{d, kind}, func(sc scanner) error {
		c, cur, err := scanRow(sc)
		if err != nil {
			return err
		}
		switch cur {
		case "":
			excluded++
		case currency:
			all = append(all, c)
		}
		return nil
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("candidate: select: %w", err))
	}
	if excluded > 0 {
		s.logger().Warn("candidate rows without a derivable currency left out", "component", "store", "day", day,
			"kind", kind, "excluded", excluded)
	}
	return all, nil
}

// newestRun keeps the rows of the run with the latest ComputedAt, in their order; a tie goes to the larger run id.
func newestRun(all []store.Candidate) []store.Candidate {
	out := []store.Candidate{}
	if len(all) == 0 {
		return out
	}
	best := all[0]
	for _, c := range all[1:] {
		if c.ComputedAt.After(best.ComputedAt) || (c.ComputedAt.Equal(best.ComputedAt) && c.RunID > best.RunID) {
			best = c
		}
	}
	for _, c := range all {
		if c.RunID == best.RunID {
			out = append(out, c)
		}
	}
	return out
}

func scanRow(sc scanner) (store.Candidate, string, error) {
	var c store.Candidate
	var cur string
	var day, expiry time.Time
	var next, ex *time.Time
	err := sc.Scan(&day, &c.RunID, &c.Kind, &c.InstrumentID, &c.Alias, &c.RuleVersion, &c.Issuer, &c.UnderlyingID,
		&expiry, &c.DTE, &c.Right, &c.Strike, &c.Multiplier, &c.BidEod, &c.Ask, &c.Spot, &c.BuyPrice, &c.SalePrice,
		&c.BreakEven, &c.AnnualizedYield, &c.Delta, &c.Iv, &c.Status, &c.Gates, &c.Marks, &c.Fits, &next,
		&c.EarningsState, &ex, &c.ExAmount, &c.Extrinsic, &c.Rank, &c.RankInUnderlying, &c.ComputedAt,
		&c.SettingsVersion, &cur)
	if err != nil {
		return c, "", err
	}
	c.SessionDay = contracts.Day(day.Format(time.DateOnly))
	c.Expiry = contracts.Day(expiry.Format(time.DateOnly))
	c.NextEarnings = dayPtr(next)
	c.NextExDate = dayPtr(ex)
	return c, cur, nil
}

func dayPtr(t *time.Time) *contracts.Day {
	if t == nil {
		return nil
	}
	d := contracts.Day(t.Format(time.DateOnly))
	return &d
}

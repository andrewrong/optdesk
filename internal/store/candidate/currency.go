package candidate

import (
	"context"
	"fmt"
	"regexp"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

var (
	_ candidatecur.Reader = (*Store)(nil)
	_ candidatecur.Writer = (*Store)(nil)
)

// insertInSQL is insertSQL with the currency as the last column.
var insertInSQL = "INSERT INTO candidates.option_candidate (" + columns + ", currency) VALUES (" +
	placeholders(columnCount+1) + ") ON CONFLICT DO NOTHING"

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

// CandidatesIn returns the rows of one kind of one day written by the newest run of that currency; see
// candidatecur.Reader. The query keeps one currency, so the newest run is picked among the rows of that currency.
func (s *Store) CandidatesIn(ctx context.Context, day contracts.Day, kind, currency string) ([]candidatecur.Row, error) {
	if !currencyRE.MatchString(currency) {
		return nil, permanent(fmt.Errorf("candidate: bad currency %q", currency))
	}
	all, err := s.readCurrency(ctx, day, kind, currency)
	if err != nil {
		return nil, err
	}
	newest := newestRun(all)
	out := make([]candidatecur.Row, 0, len(newest))
	for _, c := range newest {
		out = append(out, candidatecur.Row{Candidate: c, Currency: currency})
	}
	return out, nil
}

// InsertCandidatesIn inserts the rows with their currency; see candidatecur.Writer.
func (s *Store) InsertCandidatesIn(ctx context.Context, rows []candidatecur.Row) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	args := make([][]any, 0, len(rows))
	for i, r := range rows {
		if !currencyRE.MatchString(r.Currency) {
			return 0, permanent(fmt.Errorf("candidate: row %d: bad currency %q", i, r.Currency))
		}
		a, err := rowArgs(r.Candidate)
		if err != nil {
			return 0, fmt.Errorf("candidate: row %d: %w", i, err)
		}
		args = append(args, append(a, r.Currency))
	}
	n, err := s.insertAll(ctx, insertInSQL, args, rows[0].Slot)
	if err != nil {
		err = fmt.Errorf("candidate: insert: %w", err)
		if isConstraintViolation(err) {
			return 0, permanent(err)
		}
		return 0, retryable(err)
	}
	return n, nil
}

package instrument

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

var _ openquote.OptionTermsReviser = (*instrumentStore)(nil)

const (
	// closeTermsSQL closes the current version when its strike or multiplier differs from $2 and $3 and returns the
	// columns the next version keeps. ot_w_master holds UPDATE (valid_to) and SELECT on those columns (0084).
	closeTermsSQL = `UPDATE master.option_terms SET valid_to = now() WHERE instrument_id = $1 AND valid_to IS NULL
AND (strike IS DISTINCT FROM $2::numeric OR multiplier IS DISTINCT FROM $3::numeric)
RETURNING "right", strike_currency, to_char(expiration_date, 'YYYY-MM-DD'), exercise_style, settlement_type`

	// insertRevisedTermsSQL arguments: instrument_id, right, strike, currency, multiplier, expiration date, style,
	// settlement type. valid_from is the database now(), the valid_to of the closed version.
	insertRevisedTermsSQL = `INSERT INTO master.option_terms
  (instrument_id, "right", strike, strike_currency, multiplier, expiration_date, exercise_style, settlement_type, valid_from)
VALUES ($1, $2, $3::numeric, $4, $5::numeric, $6::date, $7, $8, now())`

	// insertExclusionSQL marks the capture of the instrument wrong from the session day on; a second one is a no-op.
	insertExclusionSQL = `INSERT INTO master.option_capture_exclusion (instrument_id, from_session_day, reason)
VALUES ($1, $2::date, $3) ON CONFLICT (instrument_id, from_session_day) DO NOTHING`
)

// ReviseOptionTerms closes the current terms version of the instrument when its strike or multiplier differs from the
// revision, inserts the new current version and marks the capture wrong from r.Day, in one transaction. It reports
// whether the terms changed.
func (s *instrumentStore) ReviseOptionTerms(ctx context.Context, r openquote.OptionTermsRevision) (bool, error) {
	if r.InstrumentID <= 0 || !decimalRe.MatchString(r.Strike) || !decimalRe.MatchString(r.Multiplier) {
		return false, permanent(fmt.Errorf("instrument: revise terms: instrument %d, strike %q or multiplier %q is invalid", r.InstrumentID, r.Strike, r.Multiplier))
	}
	if _, err := time.Parse(time.DateOnly, string(r.Day)); err != nil {
		return false, permanent(fmt.Errorf("instrument: revise terms: day %q is not a date", r.Day))
	}
	changed := false
	err := s.db.InTx(ctx, func(tx execer) error {
		changed = false
		var right, cur, expiry, style, settle string
		err := tx.Query(ctx, closeTermsSQL, []any{r.InstrumentID, r.Strike, r.Multiplier}, func(sc scanner) error {
			changed = true
			return sc.Scan(&right, &cur, &expiry, &style, &settle)
		})
		if err != nil || !changed {
			return err
		}
		if err := tx.Exec(ctx, insertRevisedTermsSQL, r.InstrumentID, right, r.Strike, cur, r.Multiplier, expiry, style, settle); err != nil {
			return err
		}
		return tx.Exec(ctx, insertExclusionSQL, r.InstrumentID, string(r.Day), r.Reason)
	})
	if err != nil {
		return false, asTyped(err, "revise option terms")
	}
	return changed, nil
}

package instrument

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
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

	// closeGroupTermsSQL closes the current version of the instrument when its strike, multiplier, right or expiry
	// differs from the revision ($2 strike, $3 multiplier, $4 right or '', $5 expiry or ''), and returns the columns the
	// next version keeps and the day the closed version became valid.
	closeGroupTermsSQL = `UPDATE master.option_terms SET valid_to = now() WHERE instrument_id = $1 AND valid_to IS NULL
AND (strike IS DISTINCT FROM $2::numeric OR multiplier IS DISTINCT FROM $3::numeric
  OR "right" IS DISTINCT FROM COALESCE(NULLIF($4::text, ''), "right")
  OR expiration_date IS DISTINCT FROM COALESCE(NULLIF($5::text, '')::date, expiration_date))
RETURNING "right", strike_currency, to_char(expiration_date, 'YYYY-MM-DD'), exercise_style, settlement_type,
  to_char(valid_from::date, 'YYYY-MM-DD')`

	// closeOldOSISQL closes the open osi identifier of each instrument ($1 ids) whose value differs from its new one
	// ($2, same order).
	closeOldOSISQL = `UPDATE master.instrument_identifier i SET valid_to = now()
FROM unnest($1::bigint[], $2::text[]) AS n(id, osi)
WHERE i.instrument_id = n.id AND i.scheme = 'osi' AND i.valid_to IS NULL AND i.value <> n.osi`

	// insertNewOSISQL binds the osi value to the instrument unless it already holds it.
	insertNewOSISQL = `INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from)
SELECT $1::bigint, 'osi', $2::text, now()
WHERE NOT EXISTS (SELECT 1 FROM master.instrument_identifier
  WHERE instrument_id = $1 AND scheme = 'osi' AND value = $2 AND valid_to IS NULL)`

	// conidsSQL reads the instruments bound to the conids now.
	conidsSQL = `SELECT value, instrument_id FROM master.instrument_identifier
WHERE scheme = 'ibkr_conid' AND value = ANY($1::text[]) AND valid_to IS NULL`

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

// closedTerms is a current version closed by a group revision, with what the next version keeps.
type closedTerms struct {
	rev                                        openquote.OptionTermsRevision
	right, cur, expiry, style, settle, validOn string
}

// ReviseGroupTerms revises the terms of a group in one transaction; see openquote.OptionTermsReviser.
func (s *instrumentStore) ReviseGroupTerms(ctx context.Context, revs []openquote.OptionTermsRevision) ([]int64, error) {
	for _, r := range revs {
		if err := checkRevision(r); err != nil {
			return nil, err
		}
	}
	var changed []int64
	err := s.db.InTx(ctx, func(tx execer) error {
		closed, err := closeTerms(ctx, tx, revs)
		if err != nil {
			return err
		}
		changed = changed[:0]
		for _, c := range closed {
			changed = append(changed, c.rev.InstrumentID)
		}
		return insertRevised(ctx, tx, closed)
	})
	if err != nil {
		return nil, asTyped(err, "revise group terms")
	}
	return changed, nil
}

func checkRevision(r openquote.OptionTermsRevision) error {
	if r.InstrumentID <= 0 || !decimalRe.MatchString(r.Strike) || !decimalRe.MatchString(r.Multiplier) {
		return permanent(fmt.Errorf("instrument: revise terms: instrument %d, strike %q or multiplier %q is invalid", r.InstrumentID, r.Strike, r.Multiplier))
	}
	if _, err := time.Parse(time.DateOnly, string(r.Day)); err != nil {
		return permanent(fmt.Errorf("instrument: revise terms: day %q is not a date", r.Day))
	}
	for _, d := range []contracts.Day{r.Expiry, r.ExclusionFrom} { // optional
		if _, err := time.Parse(time.DateOnly, string(d)); d != "" && err != nil {
			return permanent(fmt.Errorf("instrument: revise terms: day %q is not a date", d))
		}
	}
	return nil
}

// closeTerms closes the current version of each revision that changes it.
func closeTerms(ctx context.Context, tx execer, revs []openquote.OptionTermsRevision) ([]closedTerms, error) {
	var closed []closedTerms
	for _, r := range revs {
		c := closedTerms{rev: r}
		found := false
		err := tx.Query(ctx, closeGroupTermsSQL, []any{r.InstrumentID, r.Strike, r.Multiplier, r.Right, string(r.Expiry)}, func(sc scanner) error {
			found = true
			return sc.Scan(&c.right, &c.cur, &c.expiry, &c.style, &c.settle, &c.validOn)
		})
		if err != nil {
			return nil, err
		}
		if found {
			closed = append(closed, c)
		}
	}
	return closed, nil
}

// insertRevised closes the old osi identifiers of all changed instruments first, then inserts the new identifiers,
// versions and exclusions.
func insertRevised(ctx context.Context, tx execer, closed []closedTerms) error {
	var ids []int64
	var osis []string
	for _, c := range closed {
		if c.rev.OSI != "" {
			ids, osis = append(ids, c.rev.InstrumentID), append(osis, c.rev.OSI)
		}
	}
	if len(ids) > 0 {
		if err := tx.Exec(ctx, closeOldOSISQL, ids, osis); err != nil {
			return err
		}
	}
	for i, id := range ids {
		if err := tx.Exec(ctx, insertNewOSISQL, id, osis[i]); err != nil {
			return err
		}
	}
	for _, c := range closed {
		r := c.rev
		right, expiry := c.right, c.expiry
		if r.Right != "" {
			right = r.Right
		}
		if r.Expiry != "" {
			expiry = string(r.Expiry)
		}
		if err := tx.Exec(ctx, insertRevisedTermsSQL, r.InstrumentID, right, r.Strike, c.cur, r.Multiplier, expiry, c.style, c.settle); err != nil {
			return err
		}
		from := string(r.ExclusionFrom)
		if from == "" {
			from = c.validOn
		}
		if err := tx.Exec(ctx, insertExclusionSQL, r.InstrumentID, from, r.Reason); err != nil {
			return err
		}
	}
	return nil
}

// InstrumentsByConID returns the instrument bound to each conid valid now; see openquote.OptionTermsReviser.
func (s *instrumentStore) InstrumentsByConID(ctx context.Context, conIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(conIDs) == 0 {
		return out, nil
	}
	texts := make([]string, len(conIDs))
	for i, c := range conIDs {
		texts[i] = strconv.FormatInt(c, 10)
	}
	err := s.db.Select(ctx, conidsSQL, []any{texts}, func(sc scanner) error {
		var v string
		var id int64
		if err := sc.Scan(&v, &id); err != nil {
			return err
		}
		c, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return permanent(err)
		}
		out[c] = id
		return nil
	})
	if err != nil {
		return nil, asTyped(err, "instruments by conid")
	}
	return out, nil
}

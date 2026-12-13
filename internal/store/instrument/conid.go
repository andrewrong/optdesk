package instrument

import (
	"context"
	"strconv"

	"github.com/andrewrong/optdesk/internal/store"
)

const (
	// conIDByNameSQL reads the ibkr_conid valid now of the instrument of a type and name.
	conIDByNameSQL = `SELECT d.value FROM master.instrument i
JOIN master.instrument_identifier d ON d.instrument_id = i.instrument_id AND d.scheme = 'ibkr_conid' AND d.valid_to IS NULL
WHERE i.instrument_type = $1 AND i.name = $2 ORDER BY i.instrument_id LIMIT 1`

	// currentConIDSQL reads the instrument of a type and name with its open ibkr_conid ('' when it has none).
	currentConIDSQL = `SELECT i.instrument_id, COALESCE(d.value, '') FROM master.instrument i
LEFT JOIN master.instrument_identifier d ON d.instrument_id = i.instrument_id AND d.scheme = 'ibkr_conid' AND d.valid_to IS NULL
WHERE i.instrument_type = $1 AND i.name = $2 ORDER BY i.instrument_id LIMIT 1`

	// closeConIDSQL ends the open ibkr_conid of an instrument; the grant is UPDATE (valid_to) only (migration 0082).
	closeConIDSQL = `UPDATE master.instrument_identifier SET valid_to = now() WHERE instrument_id = $1 AND scheme = 'ibkr_conid' AND valid_to IS NULL`
)

// ConID returns the ibkr_conid valid now of the instrument of the type and name; ok is false when there is none.
func (s *instrumentStore) ConID(ctx context.Context, instrumentType, name string) (int64, bool, error) {
	var text string
	var found bool
	err := s.db.Select(ctx, conIDByNameSQL, []any{instrumentType, name}, func(r scanner) error {
		found = true
		return r.Scan(&text)
	})
	if err != nil {
		return 0, false, asTyped(err, "con_id by name")
	}
	if !found {
		return 0, false, nil
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false, permanent(err)
	}
	return id, true, nil
}

// RecordConID makes conID the valid ibkr_conid of the instrument of spec.Type and spec.Name and returns the con id it
// replaced (0 when none). An instrument that does not exist is created with spec; one that holds the same id is not
// written. A different id is closed (valid_to) and the new one inserted, in one transaction.
func (s *instrumentStore) RecordConID(ctx context.Context, spec store.InstrumentSpec, conID int64) (int64, error) {
	key := store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(conID, 10)}
	if err := checkInput(key, spec, nil); err != nil {
		return 0, err
	}
	if spec.Status == "" {
		spec.Status = defaultStat
	}
	var previous int64
	err := s.db.InTx(ctx, func(tx execer) error {
		var err error
		previous, err = recordConIDTx(ctx, tx, key, spec)
		return err
	})
	if err != nil {
		return 0, asTyped(err, "record con_id")
	}
	return previous, nil
}

func recordConIDTx(ctx context.Context, tx execer, key store.Identifier, spec store.InstrumentSpec) (int64, error) {
	if err := tx.Exec(ctx, lockSQL, "ibkr_conid_name", spec.Type+":"+spec.Name); err != nil {
		return 0, err
	}
	var id int64
	var held string
	var found bool
	err := tx.Query(ctx, currentConIDSQL, []any{spec.Type, spec.Name}, func(r scanner) error {
		found = true
		return r.Scan(&id, &held)
	})
	if err != nil {
		return 0, err
	}
	if !found {
		var termsClass string
		_, err := resolveTx(ctx, tx, key, spec, nil, &termsClass, nil)
		return 0, err
	}
	if held == key.Value {
		return parseHeld(held), nil
	}
	if held != "" {
		if err := tx.Exec(ctx, closeConIDSQL, id); err != nil {
			return 0, err
		}
	}
	return parseHeld(held), tx.Exec(ctx, insertIdentifierSQL, id, key.Scheme, key.Value)
}

// parseHeld is the con id of a stored text, 0 for no text.
func parseHeld(text string) int64 {
	n, _ := strconv.ParseInt(text, 10, 64)
	return n
}

// identifierByNameSQL reads the identifier valid now of one scheme of the instrument of a type and name.
const identifierByNameSQL = `SELECT d.value FROM master.instrument i
JOIN master.instrument_identifier d ON d.instrument_id = i.instrument_id AND d.scheme = $3 AND d.valid_to IS NULL
WHERE i.instrument_type = $1 AND i.name = $2 ORDER BY i.instrument_id, d.valid_from DESC LIMIT 1`

// SchemeIdentifier returns the identifier valid now of the scheme for the instrument of the type and name; ok is false when
// there is none.
func (s *instrumentStore) SchemeIdentifier(ctx context.Context, instrumentType, name, scheme string) (string, bool, error) {
	var value string
	var found bool
	err := s.db.Select(ctx, identifierByNameSQL, []any{instrumentType, name, scheme}, func(r scanner) error {
		found = true
		return r.Scan(&value)
	})
	if err != nil {
		return "", false, asTyped(err, "identifier by name")
	}
	return value, found, nil
}

package instrument

import (
	"context"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/store"
)

// selectNamed is the one implementation behind StockIDs, IndexIDs and InstrumentNames: it refuses more than limit keys
// and a key equal to zero (the zero value of K; zeroWhat names it in the error) as Permanent, makes no database call
// for an empty keys, reads sql with keys as $1, and returns the rows ordered by InstrumentID. label names the reader
// in errors; keyWord is "names" or "ids".
func selectNamed[K comparable](ctx context.Context, db database, label, keyWord, zeroWhat, sql string, limit int, keys []K) ([]store.InstrumentName, error) {
	if len(keys) > limit {
		return nil, permanent(fmt.Errorf("instrument: %s: %d %s, at most %d", label, len(keys), keyWord, limit))
	}
	var zero K
	if slices.Contains(keys, zero) {
		return nil, permanent(fmt.Errorf("instrument: %s: %s", label, zeroWhat))
	}
	if len(keys) == 0 {
		return nil, nil
	}
	var out []store.InstrumentName
	err := db.Select(ctx, sql, []any{keys}, func(r scanner) error {
		var n store.InstrumentName
		if err := r.Scan(&n.InstrumentID, &n.Type, &n.Name); err != nil {
			return err
		}
		out = append(out, n)
		return nil
	})
	if err != nil {
		return nil, asTyped(err, label)
	}
	slices.SortFunc(out, func(a, b store.InstrumentName) int {
		switch {
		case a.InstrumentID < b.InstrumentID:
			return -1
		case a.InstrumentID > b.InstrumentID:
			return 1
		}
		return 0
	})
	return out, nil
}

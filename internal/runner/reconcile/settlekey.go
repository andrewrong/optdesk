package reconcile

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Settle marks key of day as having no value when the day expects it and it has no mark: whoever keeps the books of
// its source gave it up, or confirmed there is none, so no run of it will mark it. What waits for it is woken. A
// reconciler not built by this package is left alone.
func Settle(ctx context.Context, rec any, day contracts.Day, key contracts.ExpectedKey) error {
	r, ok := rec.(*reconciler)
	if !ok {
		return nil
	}
	expected, _, err := r.ledger.Expected(ctx, day)
	if err != nil {
		return fmt.Errorf("settle %s of %s: %w", key.DatasetID, day, err)
	}
	present, err := r.ledger.Present(ctx, day)
	if err != nil {
		return fmt.Errorf("settle %s of %s: %w", key.DatasetID, day, err)
	}
	if _, marked := present[key]; marked || !containsKey(expected, key) {
		return nil
	}
	if err := r.ledger.MarkPresent(ctx, day, key, store.StatusNoValue); err != nil {
		return fmt.Errorf("settle %s of %s: %w", key.DatasetID, day, err)
	}
	r.board.mark(day, key)
	return nil
}

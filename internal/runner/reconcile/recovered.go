package reconcile

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// recoveryTaker is the optional method of a job whose run can fill keys it was not asked for, of any day.
type recoveryTaker interface {
	TakeRecovered() map[contracts.Day][]contracts.ExpectedKey
}

// markRecovered marks present the keys the job filled besides the one it ran.
func (k *keyRunner) markRecovered(ctx context.Context, job contracts.Job) error {
	t, ok := job.(recoveryTaker)
	if !ok {
		return nil
	}
	for day, keys := range t.TakeRecovered() {
		for _, key := range keys {
			if err := k.ops.MarkPresent(ctx, day, key, store.StatusPresent); err != nil {
				return fmt.Errorf("mark recovered key of %s: %w", day, err)
			}
		}
	}
	return nil
}

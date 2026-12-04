package shared

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// KeyState is what the store says about one key of a day under a dataset contract.
type KeyState string

// The states of a key under a contract.
const (
	// KeyFilled: the store holds a valid value; nothing is requested.
	KeyFilled KeyState = "filled"
	// KeyOpen: a gap that may be requested now (pending or overdue).
	KeyOpen KeyState = "open"
	// KeyAbandoned: a gap past its maximum publish lag with source_absent evidence; it is not requested.
	KeyAbandoned KeyState = "abandoned"
)

// GapReader answers from the store, never from the ledger's present marks, which keys of a day are filled or open.
// The reconciler and the gap syncer of this module both read it, so the type lives in the package they share.
type GapReader interface {
	KeyStates(ctx context.Context, day contracts.Day) (map[contracts.ExpectedKey]KeyState, error)
}

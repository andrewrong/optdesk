// Package workitemapi declares the work ledger: one row per (dataset, subject, day) saying what is left to do for it
// (docs/contracts/store/workitem.md). It holds declarations only, so that the store implementation and the callers of
// the rules (internal/store/workitem) share the types.
package workitemapi

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// State is where an item stands.
type State string

// The states. StatePending, StateRunning and StateRetry are open; the others are finished.
const (
	StatePending       State = "pending"
	StateRunning       State = "running"
	StateRetry         State = "retry"
	StateDone          State = "done"
	StateConfirmedNone State = "confirmed_none"
	StateGivenUp       State = "given_up"
)

// Key names one item. Day is the observation day, or the first day of the observation period (a month of a monthly
// series).
type Key struct {
	DatasetID  string
	SubjectKey string
	Day        contracts.Day
}

// Item is one row of ops.work_item. A zero time is unset.
type Item struct {
	Key
	State State
	// Attempts counts the failures in a row.
	Attempts int
	// NextTryAt is set on every open item.
	NextTryAt time.Time
	// Deadline is the latest end of a running item.
	Deadline  time.Time
	LastTryAt time.Time
	// SourceReply is what the source said last, verbatim.
	SourceReply string
	// FirstNoneAt is the time of the first explicit answer "no data".
	FirstNoneAt time.Time
	// LastNoneAt is the time of the latest one; a failure or an outage leaves it.
	LastNoneAt time.Time
	// InputHash is the hash of the inputs a computed item was last computed from, "" for an item that is not
	// computed or never was.
	InputHash string
	// FormulaVersion is the version of the formula of that computation, 0 when there is none.
	FormulaVersion int
}

// Store reads and writes the items.
type Store interface {
	// Insert adds the items that are not stored yet and leaves a stored one as it is. It returns how many it added.
	Insert(ctx context.Context, items []Item) (int, error)
	// Update replaces stored items by Key, all or nothing. A key that is not stored is an error.
	Update(ctx context.Context, items []Item) error
	// Get returns the item of a key; false without an error when there is none.
	Get(ctx context.Context, key Key) (Item, bool, error)
	// Due returns at most limit open items whose NextTryAt is not after now, the earliest first. A running item is
	// due only once its Deadline is before now.
	Due(ctx context.Context, now time.Time, limit int) ([]Item, error)
	Close() error
}

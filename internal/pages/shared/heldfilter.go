package shared

import (
	"context"
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// HeldFilter splits the ledger positions of alias on the page day: held are the positions a page counts, with
// the quantity still held, and closed names the open legs the newer account capture no longer holds. A filter
// that cannot tell holds everything.
type HeldFilter func(ctx context.Context, alias string, day contracts.Day,
	ps []compute.LedgerPosition) (held []compute.LedgerPosition, closed []string)

// Apply is f on ps; a nil f holds every position.
func (f HeldFilter) Apply(ctx context.Context, alias string, day contracts.Day,
	ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
	if f == nil {
		return ps, nil
	}
	return f(ctx, alias, day, ps)
}

// ClosedNote is the one line a page writes about the legs suspected closed; no leg gives no line.
func ClosedNote(closed []string) string {
	if len(closed) == 0 {
		return ""
	}
	return fmt.Sprintf(closedNoteFormat, len(closed), strings.Join(closed, closedNoteSeparator))
}

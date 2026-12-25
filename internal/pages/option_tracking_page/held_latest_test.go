package option_tracking_page

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

func TestTrackingHeldUnchangedAfterLatest(t *testing.T) {
	t.Parallel()
	opt := store.Position{SecType: "option", Symbol: "AAPL", Expiry: "2026-12-18", Strike: "150", Right: "put", Quantity: "-1"}
	stk := store.Position{SecType: "stock", Symbol: "AAPL", Quantity: "100"}
	for _, tc := range []struct {
		name  string
		day   string
		rows  []store.Position
		known bool
		held  int
	}{
		{"six days back is the last looked at", "2026-11-04", []store.Position{opt}, true, 1},
		{"seven days back is not looked at", "2026-11-03", []store.Position{opt}, false, 0},
		{"a day with only stock is known and empty", "2026-11-09", []store.Position{stk}, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRig()
			r.positions[tc.day] = tc.rows
			in, _, _, err := gather(context.Background(), r.config(), "main", buildDay)
			if err != nil {
				t.Fatal(err)
			}
			if in.HeldKnown != tc.known || len(in.Held) != tc.held || (in.Held != nil) != tc.known {
				t.Fatalf("known = %v held = %v", in.HeldKnown, in.Held)
			}
		})
	}
}

package reconcile

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// covers: A1
func TestClosePartialApartFromExpired(t *testing.T) {
	t.Parallel()
	retryable := string(contracts.Retryable)
	cases := []struct {
		name string
		runs []store.Run
		want string
	}{
		{"done with usable rows and no mark", []store.Run{{ID: "1", Status: store.RunDone, ReturnedN: 70, UsableN: 65}}, "partial"},
		{"cut run with usable rows", []store.Run{{ID: "1", Status: store.RunPartial, ReturnedN: 70, UsableN: 65}}, "partial"},
		{"retryable run with usable rows", []store.Run{{ID: "1", Status: store.RunDone, ErrorCode: retryable, ReturnedN: 5, UsableN: 2}}, "partial"},
		{"done with no usable rows", []store.Run{{ID: "1", Status: store.RunDone, ReturnedN: 70}}, reasonExpired},
		{"retryable run with no usable rows", []store.Run{{ID: "1", Status: store.RunDone, ErrorCode: retryable}}, reasonExpired},
		{"cut run with no usable rows", []store.Run{{ID: "1", Status: store.RunPartial}}, reasonExpired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			idx, reason, ok := closeRow(c.runs, time.Time{}, time.Time{})
			if !ok || idx != 0 || reason != c.want {
				t.Fatalf("closeRow = %d %q %v, want 0 %q", idx, reason, ok, c.want)
			}
		})
	}
}

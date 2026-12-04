package option_boards

import (
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// covers: A2
func TestBoardsSharedGates(t *testing.T) {
	t.Parallel()
	_, err := shared.ParseGates(`[{"gate":"Q","status":"pass"}]`)
	if !errors.Is(err, shared.ErrBadGates) {
		t.Fatalf("err = %v, want shared.ErrBadGates", err)
	}
	gates, err := shared.ParseGates(`[{"gate":"quote","status":"pass","reason":""}]`)
	if err != nil || len(gates) != 1 || gates[0].Gate != "quote" {
		t.Fatalf("parseGates = %v, %v", gates, err)
	}
}

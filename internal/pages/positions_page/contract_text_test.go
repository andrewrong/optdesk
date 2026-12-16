package positions_page

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

func TestContractTextSameAcrossPages(t *testing.T) {
	t.Parallel()
	// covers: A2
	p := store.Position{Symbol: "PDD", Expiry: "2026-12-18", Strike: "90.0", Right: "call", Currency: "USD"}
	if got, want := optionCode(p), "PDD 2026-12-18 call 90"; got != want {
		t.Errorf("optionCode = %q, want %q", got, want)
	}
}

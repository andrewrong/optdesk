package option_tracking_page

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/trackapi"
)

func TestContractTextSameAcrossPages(t *testing.T) {
	t.Parallel()
	// covers: A2
	o := trackapi.TrackedOption{Underlying: "PDD", Right: "call", Strike: "90", Expiry: "2026-12-18", Currency: "USD"}
	got, ok := openContract(o).(valueCell)
	if !ok || got.Text != "PDD 2026-12-18 call 90" {
		t.Errorf("tracking contract = %#v, want text %q", got, "PDD 2026-12-18 call 90")
	}
}

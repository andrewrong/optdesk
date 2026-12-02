package structures_page

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

func TestCoveredCurveLabelledWithStock(t *testing.T) {
	t.Parallel()
	pts := []compute.PayoffPoint{{Price: "72.0000", PnL: "-600.0000"}, {Price: "90.0000", PnL: "1200.0000"}, {Price: "108.0000", PnL: "1200.0000"}}
	be, gain, loss := coveredExtents(pts)
	if u, ok := be.(usd); !ok || u.Text != "78.0000" {
		t.Errorf("break-even = %v", be)
	}
	if u, ok := gain.(usd); !ok || u.Text != "1200.0000" {
		t.Errorf("gain = %v", gain)
	}
	if u, ok := loss.(usd); !ok || u.Text != "-600.0000" {
		t.Errorf("loss = %v", loss)
	}
	if labelWithStock != "含正股" {
		t.Errorf("label = %q", labelWithStock)
	}
}

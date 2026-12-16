package option_notices_page

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

func TestContractTextSameAcrossPages(t *testing.T) {
	t.Parallel()
	// covers: A2
	n := compute.Notice{Code: "assignment_risk", Severity: "warn", Symbol: "PDD", Contract: "PDD 2026-12-18 90 C", Expiry: "2026-12-18"}
	if got, want := noticeRowOf("a", 0, n, "2026-11-09").Contract, "PDD 2026-12-18 call 90"; got != want {
		t.Errorf("notice contract = %q, want %q", got, want)
	}
}

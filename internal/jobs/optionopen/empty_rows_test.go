package optionopen

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// A gap of NO_QUOTE rows or of rows outside the band is not in the denominator: nothing to retry.
func TestUnderShareNoQuoteAndOutsideUnchanged(t *testing.T) {
	t.Parallel()
	for _, jp := range []bool{false, true} {
		expiry := "2026-12-11"
		if jp {
			expiry = "2027-01-10"
		}
		answered := 26 // US: the live band drops 4 of the 30
		if jp {
			answered = 30
		}
		if res := runGapped(t, gappedPlan(30, 30, expiry), jp, noQuoteFirstOK(12, noQuoteQuote)); res.Err != nil || res.Usable != answered {
			t.Errorf("jp %v no quote gap: err %v usable %d, want no error with %d answered", jp, res.Err, res.Usable, answered)
		}
		if res := runGapped(t, gappedPlan(52, 8, expiry), jp, allOK); res.Err != nil || res.Usable != 8 {
			t.Errorf("jp %v outside gap: err %v usable %d, want no error with 8 ok", jp, res.Err, res.Usable)
		}
		res := runGapped(t, gappedPlan(20, 0, "2027-06-11"), jp, allOK)
		wantEnd(t, res, contracts.NoValue, "all outside band")
	}
}

func wantEnd(t *testing.T, res contracts.JobResult, kind contracts.ErrorKind, text string) {
	t.Helper()
	if res.Err == nil || res.Err.Kind() != kind || !strings.Contains(res.Err.Error(), text) {
		t.Errorf("err %v, want kind %v with %q", res.Err, kind, text)
	}
}

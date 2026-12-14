package fundingcalapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/fundingcal"
	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// TestFundingCalFuncContract: the implementation is assignable to Func and a caller reads labels.
func TestFundingCalFuncContract(t *testing.T) {
	t.Parallel()
	r, err := fundingcal.Default()
	if err != nil {
		t.Fatal(err)
	}
	var f fundingcalapi.Func = func(d contracts.Day, bd fundingcalapi.IsBusinessDay) ([]fundingcalapi.Label, error) {
		return fundingcal.Labels(r, d, bd)
	}
	got, err := f("2025-09-15", func(contracts.Day) bool { return true })
	if err != nil || len(got) != 2 || got[0] != fundingcalapi.TaxDay || got[1] != fundingcalapi.TreasurySettlement {
		t.Fatalf("got %v, %v", got, err)
	}
}

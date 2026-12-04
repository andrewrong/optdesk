package accountcapture

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// contractStart is the first session the store is expected to hold an account capture for.
const contractStart completeness.ObservationDay = "2026-11-24"

// Contract is the dataset contract of account.capture: one key per XNYS session (xnys), the key of Plan. The
// gateway gives only the present account, so the contract is not backfillable: a past gap is recorded as not
// backfillable and never requested. A valid row of any source (a Flex statement among them) completes the key.
func Contract(xnys completeness.Calendar) (completeness.Contract, error) {
	c := completeness.Contract{
		Dataset:  datasetID,
		Currency: completeness.USD,
		Scope:    completeness.ScopeHousehold,
		Zone:     completeness.ZoneDisplay,
		Class:    completeness.ClassGatewaySnap,
		Expected: completeness.Expected{
			Calendar: xnys, Frequency: completeness.Daily, Start: contractStart,
			Subjects: []completeness.Subject{{ID: runKey}},
		},
		Fetch: completeness.Fetch{Source: "ibkr_gateway", Backfillable: false},
	}
	if err := c.Validate(); err != nil {
		return completeness.Contract{}, fmt.Errorf("accountcapture: %w", err)
	}
	return c, nil
}

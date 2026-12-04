package reconcile

import (
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// missingRater is implemented by a job that counts the contracts it expected in Returned and the ones it
// collected in Usable: it declares the share of them that may be missing for the key to be present.
type missingRater interface{ MissingRateMax() float64 }

// reasonMissingBeforeClose marks a done run that left more contracts missing than the job allows: the key
// stays open and is retried.
const reasonMissingBeforeClose = "missing_contract"

// missingVerdict marks the key present when (Returned-Usable)/Returned is at most maxRate; above it the key is
// not marked and goes down the retry path.
func (k *keyRunner) missingVerdict(maxRate float64, res contracts.JobResult, rec *store.Run) (store.PresentStatus, error) {
	if float64(res.Returned-res.Usable) <= maxRate*float64(res.Returned) {
		return store.StatusPresent, nil
	}
	if rec.ReasonCode != reasonUpstreamMissing && rec.ReasonCode != reasonUpstreamPartial {
		rec.ReasonCode = reasonMissingBeforeClose
	}
	return "", nil
}

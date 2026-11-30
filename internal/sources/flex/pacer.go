package flex

import (
	"time"

	"github.com/andrewrong/optdesk/internal/sources/shared"
)

// requestInterval is the pacing rule: any two requests of the process to the service are at least
// this far apart.
const requestInterval = 7 * time.Second

// pacer is the shared request pacer fixed to requestInterval (zero value ready to use).
type pacer struct{ p shared.Pacer }

// sharedPacer is the one pacer of every client (every login) of the process.
var sharedPacer = &pacer{}

// reserve takes the next slot at the given instant and returns how long to wait. It never sleeps.
func (p *pacer) reserve(now time.Time) time.Duration {
	return p.p.Reserve(now, requestInterval)
}

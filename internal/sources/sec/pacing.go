package sec

import (
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/sources/shared"
)

// requestInterval is the pacing rule: at most 5 requests a second, counted across both endpoints.
const requestInterval = 200 * time.Millisecond

// pacer paces requests on the injected clock using the shared implementation.
type pacer struct {
	clk clock.Clock
	p   shared.Pacer
}

func newPacer(clk clock.Clock) *pacer {
	return &pacer{clk: clk}
}

// reserve takes the next slot and returns how long the caller must wait before using it.
func (p *pacer) reserve() time.Duration { return p.p.Reserve(p.clk.Now(), requestInterval) }

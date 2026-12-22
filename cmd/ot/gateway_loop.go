package main

import (
	"context"
	"time"

	"github.com/jonboulle/clockwork"
)

const (
	// gatewayNoticeEvery is how often the gateway pass runs.
	gatewayNoticeEvery = 2 * time.Minute
	// gatewayPassTimeout bounds one gateway pass.
	gatewayPassTimeout = time.Minute
)

// startGatewayLoop runs the gateway pass now and then every gatewayNoticeEvery, on its own goroutine, so that a long
// reconcile or sync of the ticker does not delay it. The returned func stops the loop and waits for it.
func startGatewayLoop(ctx context.Context, clk clockwork.Clock, g notifyingGaps) (stop func()) {
	if g.gateways == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	t := clk.NewTicker(gatewayNoticeEvery)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer t.Stop()
		for ctx.Err() == nil {
			pctx, pcancel := clockTimeout(ctx, clk, gatewayPassTimeout)
			g.notifyGateways(pctx)
			pcancel()
			select {
			case <-ctx.Done():
			case <-t.Chan():
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

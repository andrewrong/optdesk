package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
)

// gatewayOutage answers reconcile.GatewayCheck from the rows of the gateway state: the gateway is down when it has
// rows and every one of them is down (a job may use any gateway, so one that is up leaves the key to be run). A row
// set that cannot be read answers false: a key is never ended unfillable on a guess.
type gatewayOutage struct {
	read func(ctx context.Context) ([]gatewaystate.State, error)
}

func (g gatewayOutage) Down(ctx context.Context) bool {
	rows, err := g.read(ctx)
	if err != nil || len(rows) == 0 {
		return false
	}
	for _, r := range rows {
		if !r.Down {
			return false
		}
	}
	return true
}

// outageCheck is what the key runner asks (reconcile.GatewayCheck); held as an interface here, like the stores.
type outageCheck interface {
	Down(ctx context.Context) bool
}

// withGatewayOutage gives the key runner the gateway state of the pages line. Without the line nothing is given.
func withGatewayOutage(ctx context.Context, a *app, pagesDSN string, kr any) {
	if pagesDSN == "" {
		return
	}
	var chk outageCheck = gatewayOutage{read: func(c context.Context) ([]gatewaystate.State, error) {
		r, err := openGatewayStateReader(c, pagesDSN)
		if err != nil {
			a.log.Warn("gateway state not read", "component", "ot", "err", causeText(err))
			return nil, err
		}
		defer func() { _ = r.Close() }()
		return r.States(c)
	}}
	reconcile.WithGatewayCheck(kr, chk)
}

package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/broker/grpcbroker"
	"github.com/andrewrong/optdesk/internal/sources/yfinance"
)

// newBarsCall is the yfinance.BarsCallFunc over the RefBarsService of pyside on the Unix socket at socketPath.
func newBarsCall(socketPath string) yfinance.BarsCallFunc {
	return func(ctx context.Context, req yfinance.BarsRequest) (yfinance.BarsAnswer, error) {
		resp, err := grpcbroker.RefBars(ctx, socketPath, yfinance.ToRefBarsRequest(req))
		if err != nil {
			return yfinance.BarsAnswer{}, err
		}
		return yfinance.FromRefBarsResponse(resp), nil
	}
}

// newEarningsCall is the yfinance.EarningsCallFunc over the RefEarningsService of pyside.
func newEarningsCall(socketPath string) yfinance.EarningsCallFunc {
	return func(ctx context.Context, req yfinance.EarningsRequest) (yfinance.EarningsAnswer, error) {
		resp, err := grpcbroker.RefEarnings(ctx, socketPath, yfinance.ToRefEarningsRequest(req))
		if err != nil {
			return yfinance.EarningsAnswer{}, err
		}
		return yfinance.FromRefEarningsResponse(resp), nil
	}
}

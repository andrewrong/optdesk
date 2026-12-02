package grpcbroker

import (
	"context"
	"time"

	pb "github.com/andrewrong/optdesk/internal/contracts/genpb"
)

// refCallSlack is added to the deadline pyside is told, so that a pyside that stops its batch on time still
// has the time to answer; the caller's context bounds the call in any case.
const refCallSlack = 15 * time.Second

// RefBars asks the RefBarsService of pyside on the Unix socket at socketPath for one batch. It is lazy: nothing
// is dialed before the call, every call dials, asks once and closes, so a pyside that is down or restarted costs
// one failed batch and nothing else. An unreachable socket or a deadline is Retryable.
func RefBars(ctx context.Context, socketPath string, req *pb.RefBarsRequest) (*pb.RefBarsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.GetDeadlineSeconds())*time.Second+refCallSlack)
	defer cancel()
	conn, err := connect(ctx, socketPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	resp, err := pb.NewRefBarsServiceClient(conn).RefBars(ctx, req)
	if err != nil {
		return nil, wrapErr(ctx, "ref bars", err)
	}
	return resp, nil
}

// RefEarnings asks the RefEarningsService of pyside for one batch, lazy and Retryable on failure like RefBars.
func RefEarnings(ctx context.Context, socketPath string, req *pb.RefEarningsRequest) (*pb.RefEarningsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(req.GetDeadlineSeconds())*time.Second+refCallSlack)
	defer cancel()
	conn, err := connect(ctx, socketPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	resp, err := pb.NewRefEarningsServiceClient(conn).RefEarnings(ctx, req)
	if err != nil {
		return nil, wrapErr(ctx, "ref earnings", err)
	}
	return resp, nil
}

package main

import "github.com/andrewrong/optdesk/internal/runner"

// exeIdentity gives the tickers of one process the identity it started as. A ticker compares what its first
// call returns with the later ones (runner.ExecIdentityFunc), so one built after a reconnect must not take a
// replaced executable for its own.
type exeIdentity struct {
	read  runner.ExecIdentityFunc
	start string // "" until the first ticker has asked
}

// forTicker is the runner.ExecIdentityFunc of the next ticker. Tickers run one after the other.
func (e *exeIdentity) forTicker() runner.ExecIdentityFunc {
	asked := false
	return func() (string, error) {
		if !asked && e.start != "" {
			asked = true
			return e.start, nil
		}
		asked = true
		id, err := e.read()
		if err == nil && e.start == "" {
			e.start = id
		}
		return id, err
	}
}

package fxrefresh

import (
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sourceorder"
)

// WithSourceOrder sets the sources a job built by New asks and their order, from the fx_rate entry of c: ibkr_midpoint
// (upsert, the result of Run) and fred_h10 (insert only). The order must hold ibkr_midpoint and no other source; a
// source it leaves out is not asked. Another job is left alone; an order that fails these is an error.
func WithSourceOrder(j contracts.Job, c sourceorder.Config) error {
	jb, ok := j.(*job)
	if !ok {
		return nil // a job New did not build (a fake) is left alone
	}
	order := c.Fetch("fx_rate", "default")
	if !slices.Contains(order, sourceMidpoint) {
		return fmt.Errorf("fxrefresh: the fx_rate order %v must list %s: it is the source of the run result", order, sourceMidpoint)
	}
	for _, s := range order {
		if s != sourceMidpoint && s != sourceFred {
			return fmt.Errorf("fxrefresh: the fx_rate order names %q, which this job cannot serve", s)
		}
	}
	jb.order = order
	return nil
}

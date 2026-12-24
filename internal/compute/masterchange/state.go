package masterchange

import (
	"math/big"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// state gives M, the median of the last comparable quarters before, and the word for the activity a. With too few
// quarters before, M is "".
func (r rules) state(a *big.Rat, before []*big.Rat) (string, masterchangeapi.State) {
	if len(before) < r.medianMinQuarter {
		return "", masterchangeapi.StateUnavailable
	}
	m := median(before[max(0, len(before)-r.medianQuarters):])
	switch {
	case a.Cmp(new(big.Rat).Mul(r.bigShiftMultiple, m)) >= 0 && a.Cmp(r.bigShiftFloor) >= 0:
		return text(m), masterchangeapi.StateBigShift
	case a.Cmp(r.adjustedFloor) >= 0:
		return text(m), masterchangeapi.StateAdjusted
	}
	return text(m), masterchangeapi.StateSteady
}

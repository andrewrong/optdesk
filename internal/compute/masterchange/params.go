package masterchange

import (
	"fmt"
	"math/big"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// permanent is the contracts.TypedError of an input or a Params value that is not valid.
type permanent struct{ msg string }

func (e permanent) Error() string           { return "masterchange: " + e.msg }
func (permanent) Kind() contracts.ErrorKind { return contracts.Permanent }

func invalid(format string, args ...any) error { return permanent{fmt.Sprintf(format, args...)} }

// DefaultParams are the trial numbers of masters_rules_v1, to be calibrated by replay.
func DefaultParams() masterchangeapi.Params {
	return masterchangeapi.Params{
		SplitMinFactor:    2,
		SplitMaxFactor:    50,
		SplitTolerance:    "0.01",
		SplitValueLow:     "0.65",
		SplitValueHigh:    "1.35",
		CodeChangeMaxGap:  "0.20",
		BigShiftMultiple:  "2",
		BigShiftFloor:     "0.10",
		AdjustedFloor:     "0.03",
		MedianMaxQuarters: 8,
		MedianMinQuarters: 4,
	}
}

// rules are the Params as exact numbers.
type rules struct {
	splitMin, splitMax               int64
	splitTolerance                   *big.Rat
	splitValueLow, splitValueHigh    *big.Rat
	codeChangeMaxGap                 *big.Rat
	bigShiftMultiple, bigShiftFloor  *big.Rat
	adjustedFloor                    *big.Rat
	medianQuarters, medianMinQuarter int
}

func parseParams(p masterchangeapi.Params) (rules, error) {
	r := rules{splitMin: int64(p.SplitMinFactor), splitMax: int64(p.SplitMaxFactor),
		medianQuarters: p.MedianMaxQuarters, medianMinQuarter: p.MedianMinQuarters}
	if p.SplitMinFactor < 2 || p.SplitMaxFactor < p.SplitMinFactor {
		return rules{}, invalid("split factor range %d to %d", p.SplitMinFactor, p.SplitMaxFactor)
	}
	if p.MedianMinQuarters < 1 || p.MedianMaxQuarters < p.MedianMinQuarters {
		return rules{}, invalid("median quarters %d to %d", p.MedianMinQuarters, p.MedianMaxQuarters)
	}
	for _, f := range []struct {
		to         **big.Rat
		name, text string
	}{
		{&r.splitTolerance, "SplitTolerance", p.SplitTolerance},
		{&r.splitValueLow, "SplitValueLow", p.SplitValueLow},
		{&r.splitValueHigh, "SplitValueHigh", p.SplitValueHigh},
		{&r.codeChangeMaxGap, "CodeChangeMaxGap", p.CodeChangeMaxGap},
		{&r.bigShiftMultiple, "BigShiftMultiple", p.BigShiftMultiple},
		{&r.bigShiftFloor, "BigShiftFloor", p.BigShiftFloor},
		{&r.adjustedFloor, "AdjustedFloor", p.AdjustedFloor},
	} {
		v, ok := new(big.Rat).SetString(f.text)
		if !ok || v.Sign() < 0 {
			return rules{}, invalid("%s is not a number of 0 or more", f.name)
		}
		*f.to = v
	}
	return r, nil
}

package household_page

import (
	"strings"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// putCover is the bought put of a put spread that covers some contracts of a short put.
type putCover struct {
	strike    string
	contracts decimal.Decimal
}

// putCovers finds the put spreads of the replayed positions of alias and returns, by putKey of the short leg,
// the bought puts that cover it. It is nil when Config.Structures is nil.
func (c Config) putCovers(alias string, res compute.LedgerResult, sessions []contracts.Day,
	day contracts.Day) map[string][]putCover {
	if c.Structures == nil {
		return nil
	}
	st := c.Structures().Evaluate(compute.StructureInput{Alias: alias, Positions: res.Positions, Cycles: res.Cycles,
		SessionDays: sessions, AsOf: day}, compute.StructureParams{})
	out := map[string][]putCover{}
	for _, s := range st.Structures {
		if s.Kind != "put_spread" {
			continue
		}
		short, long, ok := spreadLegs(s.Legs)
		if !ok {
			continue
		}
		n := contractsOf(short.Quantity)
		if l := contractsOf(long.Quantity); l.LessThan(n) {
			n = l
		}
		k := putKey(s.Underlying, short.Strike, short.Expiry)
		out[k] = append(out[k], putCover{strike: long.Strike, contracts: n})
	}
	return out
}

// spreadLegs is the sold put and the bought put of the legs.
func spreadLegs(legs []compute.StructureLeg) (short, long compute.StructureLeg, ok bool) {
	var hasShort, hasLong bool
	for _, l := range legs {
		if l.Right != "P" {
			continue
		}
		if strings.HasPrefix(l.Quantity, "-") {
			short, hasShort = l, true
		} else {
			long, hasLong = l, true
		}
	}
	return short, long, hasShort && hasLong
}

// splitCover is o split by the covers: one obligation per cover with its paired contracts and the bought strike,
// then the contracts left uncovered in full. o itself when nothing covers it.
func splitCover(o blockapi.ObligationIn, covers []putCover) []blockapi.ObligationIn {
	total := contractsOf(o.Contracts)
	left := total
	var out []blockapi.ObligationIn
	for _, cv := range covers {
		n := cv.contracts
		if n.GreaterThan(left) {
			n = left
		}
		if !n.IsPositive() {
			continue
		}
		p := o
		p.Contracts, p.ProtectStrike = n.String(), cv.strike
		p.PremiumIncome = premiumShare(o.PremiumIncome, n, total)
		out = append(out, p)
		left = left.Sub(n)
	}
	if len(out) == 0 {
		return []blockapi.ObligationIn{o}
	}
	if left.IsPositive() {
		rest := o
		rest.Contracts = left.String()
		rest.PremiumIncome = premiumShare(o.PremiumIncome, left, total)
		out = append(out, rest)
	}
	return out
}

// premiumShare is the part n/total of a premium text; a premium that is not a number, or a total of zero, is kept.
func premiumShare(premium string, n, total decimal.Decimal) string {
	v, err := decimal.NewFromString(strings.TrimSpace(premium))
	if err != nil || !total.IsPositive() {
		return premium
	}
	return v.Mul(n).Div(total).Round(6).String()
}

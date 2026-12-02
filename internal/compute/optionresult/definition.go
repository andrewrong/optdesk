package optionresult

import (
	"math/big"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // the definition pins America/New_York even on bare hosts

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
)

// The types of the definition are declared in compute/blockapi; the one definition below fills them.
const (
	DefinitionZone = blockapi.IncomeZone
	WindowMonth    = blockapi.WindowMonth
	WindowYTD      = blockapi.WindowYTD

	GapNoPair     = blockapi.GapNoPair
	GapNoRate     = blockapi.GapNoRate
	GapStaleRate  = blockapi.GapStaleRate
	GapNoFlexRate = blockapi.GapNoFlexRate
	GapBadFigure  = blockapi.GapBadFigure

	gapUSD         = "USD"
	definitionNote = "USD; batches by opening; net of commissions; month and YTD; options legs only"
)

type (
	FxQuote      = blockapi.FxQuote
	FxBook       = blockapi.FxBook
	IncomeInput  = blockapi.IncomeInput
	Gap          = blockapi.Gap
	IncomeWindow = blockapi.IncomeWindow
	IncomeMonth  = blockapi.IncomeMonth
	Income       = blockapi.Income
)

// NewIncome constructs the blockapi.OptionIncome that is the definition.
func NewIncome() blockapi.OptionIncome { return OptionIncomeDefinition{} }

// IsPureBuy reports a lone bought option (long call or long put, one leg): the only structure kept
// out of the open premium and the max loss. A debit spread is not one.
func IsPureBuy(s compute.Structure) bool {
	return len(s.Legs) == 1 && (s.Kind == "long_put" || s.Kind == "long_call")
}

// PureBuyPositions lists the positions of the lone bought structures, as IncomeInput.PureBuy wants them.
func PureBuyPositions(structures []compute.Structure) map[string]bool {
	out := map[string]bool{}
	for _, s := range structures {
		if IsPureBuy(s) {
			out[s.Legs[0].PositionID] = true
		}
	}
	return out
}

type usd struct {
	in   IncomeInput
	gaps []Gap
	used map[string]FxQuote
}

// OptionIncomeDefinition is the one definition of option income on the home page: option
// legs only, every currency converted to USD, counted in opening batches, premium and
// realized net of commissions, windows this month and this year to date by the date of
// now in DefinitionZone. A converted-at-latest amount needs a rate that is not stale
// (fxpairs.FxStaleDay); a closed piece is converted at the rate of its opening day, or at
// the Flex fxRateToBase when it opened before the first stored day of the pair. An amount
// that cannot be converted is a gap and never counted as 1.
type OptionIncomeDefinition struct{}

// Income computes the definition of the input; see OptionIncomeDefinition.
func (OptionIncomeDefinition) Income(in IncomeInput) Income {
	loc, err := time.LoadLocation(DefinitionZone)
	if err != nil {
		loc = time.UTC
	}
	today := in.Now.In(loc)
	to := contracts.Day(today.Format("2006-01-02"))
	monthFrom := contracts.Day(today.Format("2006-01") + "-01")
	yearFrom := contracts.Day(today.Format("2006") + "-01-01")
	if len(in.Structures) > 0 {
		pb := PureBuyPositions(in.Structures)
		for id := range in.PureBuy {
			pb[id] = true
		}
		in.PureBuy = pb
	}
	c := &usd{in: in, used: map[string]FxQuote{}}

	wins := []*winAcc{newWin(WindowMonth, monthFrom, to), newWin(WindowYTD, yearFrom, to)}
	months := map[string]*monthAcc{}
	openPrem := new(big.Rat)
	openN := 0
	factors := map[string]string{}
	for _, p := range in.Positions {
		if p.Status == "open" {
			if _, seen := factors[p.Currency]; !seen {
				if f, ok := c.factor(p); ok {
					factors[p.Currency] = f.FloatString(12)
				}
			}
			if in.PureBuy[p.PositionID] {
				continue
			}
			if v, ok := c.latestNet(p); ok {
				openPrem.Add(openPrem, v)
				openN++
			}
		}
		c.account(p, wins, months, yearFrom, to)
	}
	out := Income{
		Note: definitionNote, OpenPremium: fixed(openPrem, 4), OpenPieces: openN, RatesUsed: c.used, Factors: factors,
		LoneBuys: loneBuys(in.Structures), LastTradeDay: lastTradeDay(in.Positions), Gaps: dedupGaps(c.gaps),
	}
	for _, w := range wins {
		out.Windows = append(out.Windows, w.print())
	}
	keys := make([]string, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Months = append(out.Months, IncomeMonth{Month: k, Realized: fixed(months[k].sum, 4), ClosedPremium: fixed(months[k].prem, 4), Pieces: months[k].n})
	}
	return out
}

type winAcc struct {
	name                          string
	from, to                      contracts.Day
	batchesSold, batchesBought    map[string]bool
	soldPrem, boughtPrem          *big.Rat
	closed                        int
	realized, closedPrem, soldRea *big.Rat
}

func newWin(name string, from, to contracts.Day) *winAcc {
	return &winAcc{name: name, from: from, to: to, batchesSold: map[string]bool{}, batchesBought: map[string]bool{},
		soldPrem: new(big.Rat), boughtPrem: new(big.Rat), realized: new(big.Rat), closedPrem: new(big.Rat), soldRea: new(big.Rat)}
}

func (w *winAcc) has(d contracts.Day) bool { return d != "" && d >= w.from && d <= w.to }

func (w *winAcc) print() IncomeWindow {
	out := IncomeWindow{
		Name: w.name, From: string(w.from), To: string(w.to),
		SoldBatches: len(w.batchesSold), BoughtBatches: len(w.batchesBought),
		SoldPremium: fixed(w.soldPrem, 4), BoughtPremium: fixed(w.boughtPrem, 4),
		ClosedPieces: w.closed, Realized: fixed(w.realized, 4), ClosedPremium: fixed(w.closedPrem, 4),
		SoldRealized: fixed(w.soldRea, 4),
	}
	if w.closedPrem.Sign() != 0 {
		out.KeptShare = fixed(new(big.Rat).Quo(w.soldRea, w.closedPrem), 6)
	}
	return out
}

type monthAcc struct {
	sum, prem *big.Rat
	n         int
}

// BatchID is the opening batch of a position: the position id without its piece suffix.
func BatchID(positionID string) string {
	if i := strings.LastIndex(positionID, ":"); i > 0 {
		return positionID[:i]
	}
	return positionID
}

// account adds one position to the windows and months. Opening figures use the rate of the
// position's own currency at the same conversion as its close (closed) or the latest (open).
func (c *usd) account(p compute.LedgerPosition, wins []*winAcc, months map[string]*monthAcc, yearFrom, to contracts.Day) {
	qty, okq := parse(p.Quantity)
	prem, okp := parse(p.PremiumIncome)
	comm, okc := parse(p.Commissions)
	if !okq || !okp || !okc {
		c.gap(p, GapBadFigure)
		return
	}
	rate, ok := c.factor(p)
	if !ok {
		return
	}
	net := new(big.Rat).Sub(prem, comm)
	net.Mul(net, rate)
	sold := qty.Sign() < 0
	for _, w := range wins {
		if w.has(p.OpenedOn) {
			opening := c.openingNet(p, rate)
			if sold {
				w.batchesSold[BatchID(p.PositionID)] = true
				w.soldPrem.Add(w.soldPrem, opening)
			} else {
				w.batchesBought[BatchID(p.PositionID)] = true
				w.boughtPrem.Add(w.boughtPrem, opening)
			}
		}
	}
	if p.Status == "open" || p.RealizedPnL == "" {
		return
	}
	realPnL, ok := parse(p.RealizedPnL)
	if !ok {
		c.gap(p, GapBadFigure)
		return
	}
	realPnL = new(big.Rat).Mul(realPnL, rate)
	for _, w := range wins {
		if !w.has(p.ClosedOn) {
			continue
		}
		w.closed++
		w.realized.Add(w.realized, realPnL)
		if sold {
			w.soldRea.Add(w.soldRea, realPnL)
			w.closedPrem.Add(w.closedPrem, c.openingNet(p, rate))
		}
	}
	if p.ClosedOn >= yearFrom && p.ClosedOn <= to {
		m := string(p.ClosedOn[:7])
		if months[m] == nil {
			months[m] = &monthAcc{sum: new(big.Rat), prem: new(big.Rat)}
		}
		if sold {
			months[m].prem.Add(months[m].prem, c.openingNet(p, rate))
		}
		months[m].sum.Add(months[m].sum, realPnL)
		months[m].n++
	}
}

// openingNet is the opening premium of the piece in USD: the cash of its open fills less the
// commission of those fills.
func (c *usd) openingNet(p compute.LedgerPosition, rate *big.Rat) *big.Rat {
	total := new(big.Rat)
	mult, ok := parse(p.Multiplier)
	if !ok {
		return total
	}
	for _, f := range p.Fills {
		if f.Action != "open" {
			continue
		}
		q, okq := parse(f.Quantity)
		px, okp := parse(f.Price)
		if !okq || !okp {
			continue
		}
		cash := new(big.Rat).Mul(q, px)
		cash.Mul(cash, mult).Neg(cash) // selling (negative quantity) receives cash
		if cm, ok := parse(f.Commission); ok {
			cash.Sub(cash, cm)
		}
		total.Add(total, cash)
	}
	return total.Mul(total, rate)
}

// factor is the multiplier that turns an amount of the position's currency into USD.
func (c *usd) factor(p compute.LedgerPosition) (*big.Rat, bool) {
	if p.Currency == gapUSD {
		return big.NewRat(1, 1), true
	}
	if p.Status == "open" {
		return c.latestFactor(p)
	}
	return c.openDayFactor(p)
}

func (c *usd) latestNet(p compute.LedgerPosition) (*big.Rat, bool) {
	prem, okp := parse(p.PremiumIncome)
	comm, okc := parse(p.Commissions)
	if !okp || !okc {
		c.gap(p, GapBadFigure)
		return nil, false
	}
	f, ok := c.factor(p)
	if !ok {
		return nil, false
	}
	v := new(big.Rat).Sub(prem, comm)
	return v.Mul(v, f), true
}

func (c *usd) latestFactor(p compute.LedgerPosition) (*big.Rat, bool) {
	pair, ok := fxpairs.ForCurrency(c.in.Pairs, p.Currency)
	if !ok {
		c.gap(p, GapNoPair)
		return nil, false
	}
	q, ok := c.in.FX.Latest[pair.Pair]
	r, okr := parse(q.Rate)
	if !ok || !okr || r.Sign() <= 0 {
		c.gap(p, GapNoRate)
		return nil, false
	}
	day, err := time.Parse("2006-01-02", string(q.Day))
	if err != nil || fxpairs.FxStaleDay(day, c.in.Now) {
		c.gap(p, GapStaleRate)
		return nil, false
	}
	c.used[p.Currency] = q
	return new(big.Rat).Inv(r), true
}

// openDayFactor converts a closed piece at the rate of the day it opened (the nearest stored
// day on or before it), or at the Flex rate when it opened before the first stored day.
func (c *usd) openDayFactor(p compute.LedgerPosition) (*big.Rat, bool) {
	pair, ok := fxpairs.ForCurrency(c.in.Pairs, p.Currency)
	if ok {
		if r, found := dayRate(c.in.FX.Daily[pair.Pair], p.OpenedOn); found {
			return new(big.Rat).Inv(r), true
		}
	}
	r, okr := parse(c.in.FlexRate[p.PositionID])
	if !okr || r.Sign() <= 0 {
		c.gap(p, GapNoFlexRate)
		return nil, false
	}
	return r, true
}

// dayRate finds the rate of day, or of the nearest earlier stored day; found is false when
// day is before the first stored day (or there is none).
func dayRate(daily map[contracts.Day]string, day contracts.Day) (*big.Rat, bool) {
	var best contracts.Day
	for d := range daily {
		if d <= day && d > best {
			best = d
		}
	}
	if best == "" {
		return nil, false
	}
	r, ok := parse(daily[best])
	if !ok || r.Sign() <= 0 {
		return nil, false
	}
	return r, true
}

func (c *usd) gap(p compute.LedgerPosition, reason string) {
	c.gaps = append(c.gaps, Gap{PositionID: p.PositionID, Currency: p.Currency, Reason: reason})
}

func dedupGaps(g []Gap) []Gap {
	seen := map[Gap]bool{}
	var out []Gap
	for _, x := range g {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func loneBuys(ss []compute.Structure) map[string]bool {
	out := map[string]bool{}
	for _, s := range ss {
		if IsPureBuy(s) {
			out[s.ID] = true
		}
	}
	return out
}

// lastTradeDay is the newest open, close or fill day of the positions; text order is day order.
func lastTradeDay(ps []compute.LedgerPosition) contracts.Day {
	var newest contracts.Day
	see := func(d contracts.Day) {
		if d > newest {
			newest = d
		}
	}
	for _, p := range ps {
		see(p.OpenedOn)
		see(p.ClosedOn)
		for _, f := range p.Fills {
			see(f.Day)
		}
	}
	return newest
}

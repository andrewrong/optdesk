package optionresult

import (
	"math/big"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // the definition pins America/New_York even on bare hosts

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
)

// DefinitionZone is the zone that decides which day "now" is, hence the month and the year
// of the two windows. Trade dates are calendar dates already and are not shifted.
const DefinitionZone = "America/New_York"

// Windows of the definition.
const (
	WindowMonth = "month"
	WindowYTD   = "ytd"
)

// FxQuote is one stored mid rate: units of the quote currency per one USD.
type FxQuote struct {
	Rate     string
	Day      contracts.Day
	QuotedAt time.Time
}

// FxBook is the rate data the definition reads: the latest quote and the daily rows of
// each pair (key: pair, e.g. as listed in fxpairs).
type FxBook struct {
	Latest map[string]FxQuote
	Daily  map[string]map[contracts.Day]string
}

// IncomeInput is everything the definition needs. Positions must be option legs only: stock
// legs (assignment or exercise deliveries, covered shares) are never an input.
type IncomeInput struct {
	Positions []compute.LedgerPosition
	// FlexRate is the fxRateToBase of the Flex row of a position, by PositionID.
	FlexRate map[string]string
	// PureBuy lists positions that are a single bought leg with no counter leg; they stay
	// out of the open premium (and the max loss).
	PureBuy map[string]bool
	Pairs   []fxpairs.Pair
	FX      FxBook
	Now     time.Time
}

// Gap is an amount left out of every figure, with the reason.
type Gap struct {
	PositionID, Currency, Reason string
}

// Gap reasons.
const (
	GapNoPair      = "no_pair"
	GapNoRate      = "no_rate"
	GapStaleRate   = "stale_rate"
	GapNoFlexRate  = "no_flex_rate"
	GapBadFigure   = "bad_figure"
	gapUSD         = "USD"
	definitionNote = "USD; batches by opening; net of commissions; month and YTD; options legs only"
)

// IncomeWindow is the figures of one window. Money is USD decimal text with four places.
type IncomeWindow struct {
	Name, From, To string
	// SoldBatches and BoughtBatches count opening batches opened in the window.
	SoldBatches, BoughtBatches int
	// SoldPremium is the opening premium of the sold batches opened in the window, net of
	// the commissions of the pieces; BoughtPremium the same for bought ones (negative).
	SoldPremium, BoughtPremium string
	// ClosedPieces counts pieces closed in the window; Realized is their realized result
	// (cash net of commissions, converted); ClosedPremium the opening premium of the sold
	// ones; KeptShare = Realized of sold / ClosedPremium, empty without a sold close.
	ClosedPieces                                     int
	Realized, ClosedPremium, SoldRealized, KeptShare string
}

// IncomeMonth is the realized result of the pieces closed in a month (YYYY-MM).
type IncomeMonth struct {
	Month, Realized string
	Pieces          int
}

// Income is the result of the definition.
type Income struct {
	Note    string
	Windows []IncomeWindow // month, then YTD
	Months  []IncomeMonth  // closed pieces by close month of the current year, oldest first
	// OpenPremium is the premium of the open, not pure-bought pieces net of commissions.
	OpenPremium string
	OpenPieces  int
	// RatesUsed lists the latest rate of every currency that was converted at the latest rate.
	RatesUsed map[string]FxQuote
	Gaps      []Gap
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
func OptionIncomeDefinition(in IncomeInput) Income {
	loc, err := time.LoadLocation(DefinitionZone)
	if err != nil {
		loc = time.UTC
	}
	today := in.Now.In(loc)
	to := contracts.Day(today.Format("2006-01-02"))
	monthFrom := contracts.Day(today.Format("2006-01") + "-01")
	yearFrom := contracts.Day(today.Format("2006") + "-01-01")
	c := &usd{in: in, used: map[string]FxQuote{}}

	wins := []*winAcc{newWin(WindowMonth, monthFrom, to), newWin(WindowYTD, yearFrom, to)}
	months := map[string]*monthAcc{}
	openPrem := new(big.Rat)
	openN := 0
	for _, p := range in.Positions {
		if p.Status == "open" {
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
	out := Income{Note: definitionNote, OpenPremium: fixed(openPrem, 4), OpenPieces: openN, RatesUsed: c.used, Gaps: dedupGaps(c.gaps)}
	for _, w := range wins {
		out.Windows = append(out.Windows, w.print())
	}
	keys := make([]string, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.Months = append(out.Months, IncomeMonth{Month: k, Realized: fixed(months[k].sum, 4), Pieces: months[k].n})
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
	sum *big.Rat
	n   int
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
			months[m] = &monthAcc{sum: new(big.Rat)}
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

package household_page

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Why an Exposure has no figure.
const (
	ExposureNoReader   = "no_reader"
	ExposureNoAccount  = "no_account"
	ExposureReadFailed = "read_failed"
	ExposureNoRate     = "no_rate"
	ExposureNoQuote    = "no_quote"
)

// ExposurePut is one open short put of the company: its strike and the number of contracts.
type ExposurePut = struct {
	Strike, Contracts string
}

// Exposure is what the family holds of one company, counted as the concentration of the family page.
type Exposure struct {
	// Reason says why there is no figure at all; AfterReason why only the figure after assignment is missing.
	Reason, AfterReason string
	// Value is the stock value in USD and Quantity the shares; Share and AfterShare are percent of the family net,
	// of the stock and of the stock plus the cash every short put needs.
	Value, Share, AfterShare compute.FigureValue
	Quantity                 string
	Puts                     []ExposurePut
	// Left is the number of accounts the net does not hold, LeftNoRate that one of them has no exchange rate,
	// Unread the number of counted accounts whose holdings could not be read.
	Left       int
	LeftNoRate bool
	Unread     int
	// Closed are the legs of the company suspected closed, which the puts no longer hold.
	Closed []string
}

// CompanyExposure is the Exposure of the company that trades as symbols (one per share class) on day. It reads the
// accounts, the ledgers and the closed legs as the family page does and asks the same figure for the company, so the
// classes are one company. A figure that cannot be told is a Reason, never a 0.
func CompanyExposure(ctx context.Context, c Config, symbols []string, day contracts.Day) (Exposure, error) {
	if c.Account == nil || c.Ledger == nil || c.Sessions == nil || c.Ledgers == nil || c.Figures == nil ||
		c.Family == nil || c.FamilyRisk == nil || c.Marks == nil || c.Holdings == nil || len(symbols) == 0 {
		return Exposure{Reason: ExposureNoReader}, nil
	}
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return Exposure{}, fmt.Errorf("household_page: bad day %q: %w", day, err)
	}
	sessions, err := c.sessionDays(ctx, d)
	if err != nil {
		return Exposure{Reason: ExposureReadFailed}, nil //nolint:nilerr // the reason is the answer
	}
	aliases := slices.DeleteFunc(distinctAliases(c.Aliases), func(a string) bool { return a == familyAliasKey })
	book, caps, err := c.readBook(ctx, aliases, sessions)
	if err != nil {
		return Exposure{Reason: ExposureReadFailed}, nil //nolint:nilerr // the reason is the answer
	}
	res := c.Family().Family(book)
	out := Exposure{Left: len(res.Excluded)}
	out.LeftNoRate = slices.ContainsFunc(res.Excluded, func(x blockapi.FamilyAccountOut) bool { return x.Reason == "unsupported_currency" })
	switch {
	case len(res.Included) == 0 && out.LeftNoRate:
		out.Reason = ExposureNoRate
		return out, nil
	case len(res.Included) == 0:
		out.Reason = ExposureNoAccount
		return out, nil
	case res.Net.Gap != "":
		out.Reason = ExposureNoAccount
		return out, nil
	}
	held, err := c.companyHeld(ctx, aliases, symbols, res, caps, sessions, day, &out)
	if err != nil {
		return Exposure{Reason: ExposureReadFailed}, nil //nolint:nilerr // the reason is the answer
	}
	c.countExposure(&out, held, res.Net)
	return out, nil
}

// companyHeldIn are the stock lines and the short puts of one company, under one name.
type companyHeldIn struct {
	accounts []blockapi.FamilyRiskAccountIn
	stocks   []blockapi.HeldLineIn
	rate     string
}

// classKey is a symbol without the separators of a share class, so that BRK.B and BRK B are one symbol.
func classKey(symbol string) string {
	return strings.ToUpper(strings.NewReplacer(".", "", " ", "", "-", "").Replace(symbol))
}

func (c Config) companyHeld(ctx context.Context, aliases, symbols []string, res blockapi.FamilyResult,
	caps map[string]capture, sessions []contracts.Day, day contracts.Day, out *Exposure) (companyHeldIn, error) {
	mine := map[string]bool{}
	for _, s := range symbols {
		mine[classKey(s)] = true
	}
	in := companyHeldIn{rate: res.FxRate}
	rate := c.lazyYenRate(ctx, res, caps)
	shares := decimal.Zero
	yen := false
	for i, alias := range aliases {
		if !slices.Contains(res.Included, alias) {
			continue
		}
		puts, keys, _, closed, err := c.obligationsOf(ctx, alias, sessions, contracts.Day(caps[alias].day), day, true)
		var lines []blockapi.HeldLineIn
		if err == nil {
			lines, err = c.heldLines(ctx, alias, caps[alias].day, rate)
		}
		var positions []store.Position
		if err == nil {
			positions, err = c.Account.Positions(ctx, alias, caps[alias].day)
		}
		if err != nil {
			if i == 0 {
				return in, err
			}
			out.Unread++
			continue
		}
		a := blockapi.FamilyRiskAccountIn{Alias: alias, Read: true}
		for _, p := range puts {
			if mine[classKey(p.Underlying)] {
				p.Underlying = symbols[0]
				yen = yen || p.Currency == currencyJPY
				a.Obligations = append(a.Obligations, p)
			}
		}
		in.accounts = append(in.accounts, a)
		for _, l := range lines {
			if mine[classKey(l.Underlying)] {
				l.Underlying = symbols[0]
				in.stocks = append(in.stocks, l)
			}
		}
		shares = shares.Add(sharesOf(positions, mine))
		out.addLegs(mine, keys, closed)
	}
	out.Quantity = shares.String()
	if yen && in.rate == "" {
		in.rate = rate()
	}
	return in, nil
}

// countExposure asks the figure twice, for the stock alone and with the cash the puts need.
func (c Config) countExposure(out *Exposure, held companyHeldIn, net compute.FigureValue) {
	stockOnly := blockapi.FamilyRiskIn{Stocks: held.stocks, Net: net, UsdJpy: held.rate}
	all := stockOnly
	all.Accounts = held.accounts
	zero := compute.FigureValue{Value: "0"}
	out.Value, out.Share, out.AfterShare = zero, zero, zero
	if r := c.FamilyRisk().FamilyRisk(stockOnly).Companies; len(r) > 0 {
		out.Value, out.Share = r[0].Stock, r[0].Share
		out.AfterShare = r[0].Share
	}
	if r := c.FamilyRisk().FamilyRisk(all).Companies; len(r) > 0 {
		out.AfterShare = r[0].Share
		if r[0].Put.Gap != "" {
			out.AfterReason = ExposureNoQuote
			if r[0].Put.Gap == "unsupported_currency" {
				out.AfterReason = ExposureNoRate
			}
		}
	}
	if slices.ContainsFunc(held.stocks, func(l blockapi.HeldLineIn) bool { return l.Value.Gap != "" }) {
		out.Reason = ExposureNoQuote
		if slices.ContainsFunc(held.stocks, func(l blockapi.HeldLineIn) bool { return l.Value.Gap == "unsupported_currency" }) {
			out.Reason = ExposureNoRate
		}
	}
}

// sharesOf is the number of shares the positions hold of the symbols of mine.
func sharesOf(positions []store.Position, mine map[string]bool) decimal.Decimal {
	total := decimal.Zero
	for _, p := range positions {
		if q, err := decimal.NewFromString(p.Quantity); err == nil && p.SecType == secTypeStock && mine[classKey(p.Symbol)] {
			total = total.Add(q)
		}
	}
	return total
}

// addLegs adds the short puts and the suspected closed legs of the symbols of mine.
func (e *Exposure) addLegs(mine map[string]bool, keys []ledgerPut, closed []string) {
	for _, k := range keys {
		parts := strings.Split(k.key, "|")
		if mine[classKey(parts[0])] {
			e.Puts = append(e.Puts, ExposurePut{Strike: parts[1], Contracts: k.contracts.String()})
		}
	}
	for _, leg := range closed {
		if name, _, _ := strings.Cut(leg, " "); mine[classKey(name)] {
			e.Closed = append(e.Closed, leg)
		}
	}
}

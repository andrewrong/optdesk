package optioneod

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/symbol"
)

var _ NewOptionEodHeldFunc = NewWithHeld

// NewOptionEodHeldSymbolsFunc is NewOptionEodHeldFunc with the translator last; nil means no translation.
type NewOptionEodHeldSymbolsFunc func(
	broker.Broker, store.InstrumentResolver, store.OptionEodWriter, []jobs.WatchEntry, store.AccountReader, clock.Clock,
	symbol.Translator,
) (contracts.Job, error)

var _ NewOptionEodHeldSymbolsFunc = NewWithHeldSymbols

// aliasedAccount is the reader of a job together with the owner aliases whose positions it reads; a job whose
// reader is not one has no held names.
type aliasedAccount struct {
	store.AccountReader
	aliases []string
}

// WithHeldAliases wraps a held constructor so that the job reads the positions of the given aliases
// (docs/design/account-identity.md, Decision 10). A nil or empty list means no held names, as a nil reader.
func WithHeldAliases(ctor NewOptionEodHeldSymbolsFunc, aliases []string) NewOptionEodHeldSymbolsFunc {
	aliases = append([]string(nil), aliases...)
	return func(b broker.Broker, res store.InstrumentResolver, w store.OptionEodWriter, watch []jobs.WatchEntry,
		acct store.AccountReader, clk clock.Clock, t symbol.Translator) (contracts.Job, error) {
		if acct != nil {
			acct = aliasedAccount{AccountReader: acct, aliases: aliases}
		}
		return ctor(b, res, w, watch, acct, clk, t)
	}
}

// heldLookbackDays is how many calendar days before the run day the newest position capture is searched.
const heldLookbackDays = 7

// NewWithHeld is NewWithWatch that also adds the expiry and strike of every held option (long or short, call or put) of a watched
// underlying, from the newest account.position capture of each alias, to the day's contract list whatever its
// DTE (Decisions 10 and 12), so the guard verdict is not unknown by construction. A nil reader behaves as
// NewWithWatch.
func NewWithHeld(b broker.Broker, res store.InstrumentResolver, w store.OptionEodWriter, watch []jobs.WatchEntry,
	acct store.AccountReader, clk clock.Clock) (contracts.Job, error) {
	return NewWithHeldSymbols(b, res, w, watch, acct, clk, nil)
}

// NewWithHeldSymbols is NewWithHeld with a translator that gives the option root of each underlying, as
// NewWithWatchSymbols does; a nil translator means no translation and a nil reader no held calls.
func NewWithHeldSymbols(b broker.Broker, res store.InstrumentResolver, w store.OptionEodWriter, watch []jobs.WatchEntry,
	acct store.AccountReader, clk clock.Clock, t symbol.Translator) (contracts.Job, error) {
	j, err := NewWithWatchSymbols(b, res, w, watch, clk, t)
	if err != nil {
		return nil, err
	}
	if acct == nil {
		return j, nil
	}
	jb, ok := j.(*job)
	if !ok {
		return nil, errors.New("optioneod: unexpected job type")
	}
	jb.acct = acct
	return jb, nil
}

type heldOption struct {
	expiry string // YYYYMMDD
	strike string // as the position gave it
	right  string // "C" or "P"
}

// heldOptions lists every held option of symbol, long or short, calls and puts: per alias the positions of the newest day that has any,
// searching back from day.
func (j *job) heldOptions(ctx context.Context, symbol string, day time.Time) ([]heldOption, error) {
	var out []heldOption
	var aliases []string
	if a, ok := j.acct.(aliasedAccount); ok {
		aliases = a.aliases
	}
	for _, alias := range aliases {
		for back := 0; back <= heldLookbackDays; back++ {
			d := day.AddDate(0, 0, -back).Format(time.DateOnly)
			rows, err := j.acct.Positions(ctx, alias, d)
			if err != nil {
				return nil, err
			}
			if len(rows) == 0 {
				continue
			}
			for _, p := range rows {
				if p.SecType != "option" || p.Symbol != symbol || p.Strike == "" || p.Expiry == "" {
					continue
				}
				var right string
				switch {
				case strings.EqualFold(p.Right, "call"):
					right = "C"
				case strings.EqualFold(p.Right, "put"):
					right = "P"
				default:
					continue
				}
				if q, ok := new(big.Rat).SetString(p.Quantity); !ok || q.Sign() == 0 {
					continue
				}
				out = append(out, heldOption{expiry: strings.ReplaceAll(p.Expiry, "-", ""), strike: p.Strike, right: right})
			}
			break
		}
	}
	return out, nil
}

// addHeld appends to pairs the call of every held entry that pairs does not hold yet; a strike compares by value.
func addHeld(pairs []broker.Contract, chain broker.Chain, u underlying, held []heldOption) []broker.Contract {
	seen := map[string]bool{}
	for _, p := range pairs {
		seen[pairKey(p.Expiry, p.Strike, p.Right)] = true
	}
	for _, h := range held {
		k := pairKey(h.expiry, h.strike, h.right)
		if seen[k] {
			continue
		}
		seen[k] = true
		pairs = append(pairs, broker.Contract{SecType: secOf(instrumentclass.KindOption), Symbol: u.Symbol, Exchange: chain.Exchange, Currency: u.Currency,
			Expiry: h.expiry, Strike: h.strike, Right: h.right, Multiplier: chain.Multiplier, TradingClass: chain.TradingClass})
	}
	return pairs
}

func pairKey(expiry, strike, right string) string {
	if r, ok := new(big.Rat).SetString(strings.TrimSpace(strike)); ok {
		strike = r.RatString()
	}
	return expiry + "|" + strike + "|" + right
}

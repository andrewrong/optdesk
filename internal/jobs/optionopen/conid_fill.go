package optionopen

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

// conidFiller gives a stored contract of the open scope that has no con id the one IBKR lists for it. It asks
// once per group (underlying, expiry, side, class) with the strike left empty, whatever the number of contracts of
// the group that are missing, and stores the contract it takes from the answer through the path of list.go
// (ResolveInstrument, then PutOption). A group is never asked twice in a run.
type conidFiller struct {
	lister broker.ContractLister
	inst   store.InstrumentResolver
	opts   openquote.OptionContractStore

	mu     sync.Mutex
	groups map[string]map[string]broker.Contract // group -> strike key -> listed contract; present once asked
}

// newConidFiller is nil unless every port is there and the broker lists contracts.
func newConidFiller(b broker.Broker, inst store.InstrumentResolver, opts openquote.OptionContractStore) *conidFiller {
	lister, ok := b.(broker.ContractLister)
	if !ok || inst == nil || opts == nil {
		return nil
	}
	return &conidFiller{lister: lister, inst: inst, opts: opts, groups: map[string]map[string]broker.Contract{}}
}

// conID returns the con id of ref, or 0 when the answer of its group lacks the contract (or the request failed).
func (f *conidFiller) conID(ctx context.Context, under broker.Contract, underlyingID int64, ref openquote.OptionRef) int64 {
	if f == nil {
		return 0
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	gk := fmt.Sprintf("%d|%s|%s|%s", underlyingID, ref.Expiry, ref.Right, ref.TradingClass)
	group, asked := f.groups[gk]
	if !asked {
		group = map[string]broker.Contract{}
		list, err := f.lister.ListContracts(ctx, under, ref.Expiry, ref.Right, ref.TradingClass)
		if err == nil {
			for _, c := range list {
				group[strikeKey(c.Strike)] = c
			}
		}
		f.groups[gk] = group
	}
	got, ok := group[strikeKey(ref.Strike)]
	if !ok || got.ConID <= 0 {
		return 0
	}
	if _, err := f.store(ctx, under, underlyingID, ref, got); err != nil {
		return 0
	}
	return got.ConID
}

// store writes the listed contract: the instrument by its con id (the store rebinds an osi it knew, R-optdesk-120)
// and the contract row; it returns the instrument id.
func (f *conidFiller) store(ctx context.Context, under broker.Contract, underlyingID int64, ref openquote.OptionRef, got broker.Contract) (int64, error) {
	req := broker.Contract{Symbol: under.Symbol, Expiry: strings.ReplaceAll(string(ref.Expiry), "-", ""), Right: ref.Right, Strike: ref.Strike}
	spec := store.InstrumentSpec{Type: "option", Name: strings.Join([]string{req.Symbol, req.Expiry, req.Right, req.Strike}, " "),
		Currency: ref.Currency, CalendarID: calendarOf(instrumentclass.KindOption, ref.Currency), Status: "active", PriceIncrement: "0.01", LotSize: ref.Multiplier}
	var extra []store.Identifier
	if osi, ok := osiOf(req); ok {
		extra = append(extra, store.Identifier{Scheme: "osi", Value: osi})
	}
	iid, err := f.inst.ResolveInstrument(ctx, store.Identifier{Scheme: "ibkr_conid", Value: strconv.FormatInt(got.ConID, 10)}, spec, extra)
	if err != nil {
		return 0, err
	}
	ref.InstrumentID, ref.UnderlyingID = iid, underlyingID
	return iid, f.opts.PutOption(ctx, ref)
}

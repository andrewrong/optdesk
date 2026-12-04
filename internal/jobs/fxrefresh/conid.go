package fxrefresh

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// pairSpec is the instrument of a pair in master.instrument: type fx, named "USD.JPY".
func pairSpec(p fxpairs.Pair) store.InstrumentSpec {
	return store.InstrumentSpec{Type: "fx", Name: p.Base + "." + p.Quote, Currency: p.Quote, Status: "active", PriceIncrement: "0.001", LotSize: "1"}
}

// pairContract is the IBKR contract of the pair with its con_id: the one of master.instrument_identifier, else the
// answer of one broker lookup, written back there.
func pairContract(ctx context.Context, book shared.ConIDBook, b shared.ContractResolver, p fxpairs.Pair) (broker.Contract, contracts.TypedError) {
	c := broker.Contract{SecType: p.SecType, Symbol: p.Symbol, Exchange: p.Exchange, Currency: p.Currency}
	id, err := shared.ConIDFor(ctx, book, b, pairSpec(p), c)
	if errors.Is(err, shared.ErrNotListed) {
		return c, newErr(contracts.Permanent, "%s is not listed", p.Pair)
	}
	if err != nil {
		return c, asTyped(err, contracts.Retryable)
	}
	c.ConID = id
	return c, nil
}

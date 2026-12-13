package shared

import (
	"time"

	"context"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sources"
)

// IBKRAdapter serves daily bars, FX midpoints and index series from the IBKR history client.
type IBKRAdapter struct {
	b   broker.Broker
	h   broker.HistoryClient
	ids Identifiers
	clk clock.Clock
}

// NewIBKRAdapter builds the adapter; ids holds the contract of each key it serves.
func NewIBKRAdapter(b broker.Broker, h broker.HistoryClient, ids Identifiers, clk clock.Clock) *IBKRAdapter {
	return &IBKRAdapter{b: b, h: h, ids: ids, clk: clk}
}

// Name is "ibkr".
func (*IBKRAdapter) Name() string { return "ibkr" }

// Fetch asks for the whole range in one history call (a resolve call first when the identifier has no contract id).
// A key with no identifier row is not served.
func (a *IBKRAdapter) Fetch(ctx context.Context, req sources.SeriesRequest) ([]sources.Row, error) {
	id, ok := a.ids.Lookup(req.Kind, req.Key)
	if !ok {
		return nil, noIdentifier(a.Name(), req.Kind, req.Key)
	}
	_, days, err := dayRange(req.From, req.To)
	if err != nil {
		return nil, err
	}
	c, err := a.contract(ctx, req.Key, id)
	if err != nil {
		return nil, err
	}
	now := a.clk.Now().UTC()
	q := broker.BarQuery{Contract: c, Kind: broker.BarTrades, DurationDays: days}
	if req.Kind == sources.KindFX {
		q.Kind = broker.BarMidpoint
	}
	if req.Basis == sources.BasisAdjusted {
		q.Kind = broker.BarAdjustedLast // the service refuses an End with this kind
	} else if string(req.To) < now.Format(dayLayout) {
		q.End = string(req.To)
	}
	bars, err := a.h.Bars(ctx, q)
	if err != nil {
		return nil, err // the history client's own typed error, unchanged: callers read its text and kind
	}
	var rows []sources.Row
	for _, b := range bars {
		if _, err := time.Parse(dayLayout, b.Day); err != nil {
			return nil, newTypedErr(contracts.Permanent, "shared: ibkr gave a bar with a bad day")
		}
		if contracts.Day(b.Day) <= req.To { // the service honours the duration; only a bar after the end is dropped
			rows = append(rows, ibkrRow(req, id, b, now))
		}
	}
	return rows, nil
}

func (a *IBKRAdapter) contract(ctx context.Context, key string, id Identifier) (broker.Contract, error) {
	c := broker.Contract{SecType: id.SecType, Symbol: id.Symbol, Exchange: id.Exchange, Currency: id.Currency, ConID: id.ConID}
	if c.ConID != 0 {
		return c, nil
	}
	got, err := a.b.ResolveContract(ctx, c)
	if err != nil {
		return c, err
	}
	if !got.Listed || got.Contract.ConID == 0 {
		return c, newTypedErr(contracts.Permanent, "shared: ibkr does not list %s", key)
	}
	return got.Contract, nil
}

func ibkrRow(req sources.SeriesRequest, id Identifier, b broker.Bar, now time.Time) sources.Row {
	row := sources.Row{Kind: req.Kind, Key: req.Key, Day: contracts.Day(b.Day), Status: "ok", Source: "ibkr", FetchedAt: now}
	if req.Kind == sources.KindSeries {
		row.Values = map[string]string{"value": b.Close}
		row.Unit, row.Currency = id.Unit, ""
		return row
	}
	row.Values = map[string]string{"close": b.Close}
	for k, v := range map[string]string{"open": b.Open, "high": b.High, "low": b.Low} {
		if v != "" {
			row.Values[k] = v
		}
	}
	if b.Volume != nil {
		row.Values["volume"] = *b.Volume
	}
	return row
}

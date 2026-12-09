package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

func liveOptionRef(exchange, currency string) openquote.OptionRef {
	return openquote.OptionRef{UnderlyingID: 1, InstrumentID: 2, Currency: currency, Exchange: exchange, TradingClass: "FCX",
		Multiplier: "100", Expiry: "2026-12-18", Strike: "40", Right: "P"}
}

func TestLiveQuoteOptionRoutesSmart(t *testing.T) {
	t.Parallel()
	// covers: A2
	m := liveMarket{exchange: "SMART", currency: "USD"}
	us := store.InstrumentSpec{Name: "FCX", Currency: "USD"}
	got, ok := liveTarget(m, contracts.OptionOpenItem{}, us, liveOptionRef("IBUSOPT", "USD"), 11, 22)
	require.True(t, ok)
	require.Equal(t, "SMART", got.Option.Exchange)
	require.Equal(t, int64(22), got.Option.ConID)
	require.Equal(t, "FCX", got.Option.TradingClass)
}

func TestLiveQuoteJapaneseOptionKeepsExchange(t *testing.T) {
	t.Parallel()
	m := liveMarket{exchange: "TSEJ", currency: "JPY"}
	us := store.InstrumentSpec{Name: "7203", Currency: "JPY"}
	got, ok := liveTarget(m, contracts.OptionOpenItem{}, us, liveOptionRef("OSE.JPN", "JPY"), 11, 22)
	require.True(t, ok)
	require.Equal(t, "OSE.JPN", got.Option.Exchange)
}

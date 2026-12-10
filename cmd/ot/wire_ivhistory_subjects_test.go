package main

import (
	"context"
	"sync"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
)

// contractHistory records the contract of every bar query.
type contractHistory struct {
	mu        sync.Mutex
	contracts map[string]broker.Contract
}

func (h *contractHistory) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.contracts[q.Contract.Symbol] = q.Contract
	return []broker.Bar{{Day: "2026-11-09", Open: "0.27", High: "0.30", Low: "0.26", Close: "0.281"}}, nil
}
func (*contractHistory) Close() error { return nil }

// covers: A4
func TestIvHistorySubjectsIncludeIndexesAndEtfs(t *testing.T) {
	t.Parallel()
	h := &contractHistory{contracts: map[string]broker.Contract{}}
	j, err := ivHistoryFactory(t, &ivHistoryReadings{}).ivHistory(h, listedBroker())
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := j.Plan(context.Background(), "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), "2026-11-09", keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	want := map[string][3]string{ // symbol: sec type, exchange, currency
		"SPY": {"STK", "SMART", "USD"}, "QQQ": {"STK", "SMART", "USD"},
		"IWM": {"STK", "SMART", "USD"}, "DIA": {"STK", "SMART", "USD"},
		"SPX": {"IND", "CBOE", "USD"}, "XSP": {"IND", "CBOE", "USD"}, "DJX": {"IND", "CBOE", "USD"},
		"NDX": {"IND", "NASDAQ", "USD"}, "RUT": {"IND", "RUSSELL", "USD"},
		"N225": {"IND", "OSE.JPN", "JPY"},
	}
	for sym, w := range want {
		c, ok := h.contracts[sym]
		if !ok {
			t.Errorf("%s: iv_history does not collect it", sym)
			continue
		}
		if got := [3]string{c.SecType, c.Exchange, c.Currency}; got != w {
			t.Errorf("%s: contract %v, want %v", sym, got, w)
		}
	}
	if _, ok := h.contracts["AAPL"]; !ok {
		t.Error("AAPL of the stored list is no longer collected")
	}
}

// listedBroker resolves every contract to a listed one with a con_id.
func listedBroker() *ivHistoryBroker {
	return &ivHistoryBroker{got: broker.Resolved{Listed: true, Contract: broker.Contract{ConID: 7}}}
}

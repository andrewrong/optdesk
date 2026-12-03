package positions_page_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/positions_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// flexLedger holds the stored Flex trade rows of each alias.
type flexLedger map[string][]store.FlexTradeRow

func (f flexLedger) FlexTradeRows(_ context.Context, alias string) ([]store.FlexTradeRow, error) {
	return f[alias], nil
}
func (flexLedger) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{}, false, nil
}
func (flexLedger) StoredAliases(context.Context) ([]string, error) { return nil, nil }

// flexRow is one stored EXECUTION row as the option ledger keeps it: the Flex attributes as JSON.
func flexRow(t *testing.T, alias, id string, rev int, a map[string]string) store.FlexTradeRow {
	t.Helper()
	if _, ok := a["levelOfDetail"]; !ok {
		a["levelOfDetail"] = "EXECUTION"
	}
	if _, ok := a["transactionType"]; !ok {
		a["transactionType"] = "ExchTrade"
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return store.FlexTradeRow{Alias: alias, LevelOfDetail: a["levelOfDetail"], TransactionID: id, Revision: rev,
		Attributes: string(b), Source: "flex", RecordedAt: at}
}

// flexOption is a Flex option trade (attributes as the Flex report writes them).
func flexOption(strike, buySell, qty, price, tradeDate, orderTime string) map[string]string {
	return map[string]string{
		"assetCategory": "OPT", "symbol": "XYZ   261120P00" + strike + "000", "underlyingSymbol": "XYZ", "putCall": "P",
		"strike": strike, "expiry": "20261120", "multiplier": "100", "buySell": buySell, "quantity": qty,
		"tradePrice": price, "currency": "USD", "tradeDate": tradeDate, "orderTime": orderTime,
	}
}

// statementBook is the book of a gateway alias main and a statement alias wife. The account reader answers
// the gateway execution of main (XYZ put sold at 2.6) for any alias, so a table built from it shows that row.
func statementBook(flex flexLedger) positions_page.Config {
	acc := account()
	acc.positions["wife|2026-11-10"] = acc.positions["main|2026-11-10"]
	acc.positions["wife|2026-11-09"] = []store.Position{pos("2026-11-09", "AAA", "stock", "USD", 1, "200", "138.2")}
	acc.positions["wife|2026-11-06"] = []store.Position{pos("2026-11-06", "AAA", "stock", "USD", 1, "100", "138.2")}
	c := config(acc)
	c.Statement = []string{"wife"}
	c.Ledger = flex
	return c
}

type flexTradeCells struct{ time, action, instrument, quantity, price string }

func flexCellText(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["text"].(string)
	return s
}

func flexCellReason(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["reason"].(string)
	return s
}

// tradesOf reads the trades table of the page of alias.
func flexTradesOf(t *testing.T, c positions_page.Config, alias string) ([]flexTradeCells, []any, []byte) {
	t.Helper()
	m, b := build(t, c, alias)
	rows, _ := at0(t, m, "views", 0, "trades", "rows").([]any)
	out := make([]flexTradeCells, 0, len(rows))
	for _, r := range rows {
		x, _ := r.(map[string]any)
		out = append(out, flexTradeCells{time: flexCellText(x["time"]), action: flexCellText(x["action"]), instrument: flexCellText(x["instrument"]),
			quantity: flexCellText(x["quantity"]), price: flexCellText(x["price"])})
	}
	return out, rows, b
}

func TestStatementAliasTradesFromFlex(t *testing.T) {
	t.Parallel()
	flex := flexLedger{"wife": {
		flexRow(t, "wife", "7001", 1, flexOption("100", "SELL", "-2", "2.45", "20261110", "20261110;101500")),
		flexRow(t, "wife", "7002", 1, map[string]string{
			"assetCategory": "STK", "symbol": "AAA", "buySell": "BUY", "quantity": "50", "tradePrice": "140.1",
			"currency": "USD", "tradeDate": "20261109", "dateTime": "20261109;153000",
		}),
		flexRow(t, "wife", "7003", 1, flexOption("95", "BUY", "1", "0.8", "20261110", "n/a")),
		flexRow(t, "wife", "7004", 1, map[string]string{
			"assetCategory": "CASH", "symbol": "EUR.USD", "buySell": "BUY", "quantity": "1000", "tradePrice": "1.08",
			"currency": "USD", "tradeDate": "20261110", "dateTime": "20261110;110000",
		}),
		flexRow(t, "wife", "7005", 1, flexOption("90", "SELL", "-1", "7.77", "20260901", "20260901;100000")),
	}}
	got, raw, b := flexTradesOf(t, statementBook(flex), "wife")
	validate(t, b)
	by := map[string]int{}
	for i, r := range got {
		by[r.instrument] = i
	}
	if len(got) != 3 {
		t.Fatalf("rows %+v, want the 3 Flex OPT/STK trades of the last 30 sessions and no gateway execution", got)
	}
	want := []flexTradeCells{
		{action: "卖出开仓 Sell to open", instrument: "XYZ 2026-11-20 100 put", quantity: "2 contracts", price: "$2.45/share"},
		{action: "买入开仓 Buy to open", instrument: "AAA", quantity: "50 shares", price: "$140.1/share"},
	}
	for _, w := range want {
		i, ok := by[w.instrument]
		if !ok {
			t.Fatalf("no row of %s in %+v", w.instrument, got)
		}
		g := got[i]
		if g.action != w.action || g.quantity != w.quantity || g.price != w.price {
			t.Errorf("row %+v, want %+v", g, w)
		}
	}
	if tm := got[by["XYZ 2026-11-20 100 put"]].time; !strings.HasPrefix(tm, "11-10 ") {
		t.Errorf("time of the order of 2026-11-10 is %q", tm)
	}
	if tm := got[by["AAA"]].time; !strings.HasPrefix(tm, "11-09 ") {
		t.Errorf("time of the trade of 2026-11-09 is %q", tm)
	}
	i, ok := by["XYZ 2026-11-20 95 put"]
	if !ok {
		t.Fatalf("no row of the trade with an unreadable time in %+v", got)
	}
	x, _ := raw[i].(map[string]any)
	if flexCellReason(x["time"]) != "flex_time_unknown" || got[i].price != "$0.8/share" || got[i].quantity != "1 contracts" {
		t.Errorf("row with an unreadable time %+v, time %v", got[i], x["time"])
	}
	for _, r := range got {
		if strings.Contains(r.price, "2.6/") || strings.Contains(r.price, "1.08") || strings.Contains(r.price, "7.77") {
			t.Errorf("row %+v is not a shown Flex trade", r)
		}
	}
}

func TestStatementTradesUseNewestRevision(t *testing.T) {
	t.Parallel()
	cancelled := flexOption("95", "BUY", "1", "3.33", "20261110", "20261110;120000")
	cancelled["transactionType"] = "TradeCancel"
	corrected := flexOption("90", "BUY", "1", "4.44", "20261110", "20261110;130000")
	corrected["transactionType"] = "TradeCorrect"
	flex := flexLedger{"wife": {
		flexRow(t, "wife", "8001", 2, flexOption("100", "SELL", "-1", "1.15", "20261110", "20261110;101500")),
		flexRow(t, "wife", "8001", 1, flexOption("100", "SELL", "-1", "1.10", "20261110", "20261110;101500")),
		flexRow(t, "wife", "8002", 1, cancelled),
		flexRow(t, "wife", "8003", 1, corrected),
	}}
	got, _, b := flexTradesOf(t, statementBook(flex), "wife")
	validate(t, b)
	if len(got) != 1 {
		t.Fatalf("rows %+v, want only the newest revision of 8001", got)
	}
	if g := got[0]; g.instrument != "XYZ 2026-11-20 100 put" || g.price != "$1.15/share" || g.quantity != "1 contracts" ||
		g.action != "卖出开仓 Sell to open" {
		t.Fatalf("row %+v, want revision 2 of 8001", g)
	}
}

func TestGatewayAliasTradesStillFromExecutions(t *testing.T) {
	t.Parallel()
	flex := flexLedger{
		"main": {flexRow(t, "main", "9001", 1, flexOption("100", "SELL", "-3", "9.99", "20261110", "20261110;101500"))},
		"wife": {flexRow(t, "wife", "9101", 1, flexOption("100", "SELL", "-2", "2.45", "20261110", "20261110;101500"))},
	}
	c := statementBook(flex)
	gw, gwRaw, _ := flexTradesOf(t, c, "main")
	before, beforeRaw, _ := flexTradesOf(t, config(account()), "main")
	gb, _ := json.Marshal(gwRaw)
	bb, _ := json.Marshal(beforeRaw)
	if string(gb) != string(bb) || len(gw) != 1 || gw[0].price != "$2.6/share" {
		t.Fatalf("gateway rows %+v, want the execution table %+v", gw, before)
	}
	st, _, _ := flexTradesOf(t, c, "wife")
	if len(st) != 1 || st[0].price != "$2.45/share" || st[0].quantity != "2 contracts" {
		t.Fatalf("statement rows %+v next to the gateway alias, want its Flex trade", st)
	}
}

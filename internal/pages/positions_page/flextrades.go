package positions_page

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	flexDayLayout  = "20060102"
	flexTimeLayout = "20060102;150405"
	flexOption     = instrumentclass.SecTypeOption
	flexStock      = instrumentclass.SecTypeStock
)

// executions are the fills of alias between the session days from and to: the stored Flex trades for a
// statement alias, the account's executions otherwise.
func (c Config) executions(ctx context.Context, alias, from, to string) ([]store.Execution, error) {
	if !slices.Contains(c.Statement, alias) {
		execs, err := c.Account.Executions(ctx, alias, from, to)
		if err != nil {
			return nil, fmt.Errorf("positions_page: read executions: %w", err)
		}
		return execs, nil
	}
	rows, err := c.Ledger.FlexTradeRows(ctx, alias)
	if err != nil {
		return nil, fmt.Errorf("positions_page: read flex trades: %w", err)
	}
	var out []store.Execution
	for _, r := range newestRevisions(rows) {
		if e, ok := c.flexExecution(alias, r, from, to); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// newestRevisions keeps the row of the highest revision of each TransactionID.
func newestRevisions(rows []store.FlexTradeRow) []store.FlexTradeRow {
	best := map[string]store.FlexTradeRow{}
	for _, r := range rows {
		if b, ok := best[r.TransactionID]; !ok || r.Revision > b.Revision {
			best[r.TransactionID] = r
		}
	}
	out := make([]store.FlexTradeRow, 0, len(best))
	for _, r := range best {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b store.FlexTradeRow) int { return strings.Compare(a.TransactionID, b.TransactionID) })
	return out
}

// flexExecution maps one stored Flex trade; false for a row that is no fill to show.
func (c Config) flexExecution(alias string, r store.FlexTradeRow, from, to string) (store.Execution, bool) {
	var a map[string]string
	if json.Unmarshal([]byte(r.Attributes), &a) != nil {
		return store.Execution{}, false
	}
	tt := strings.ToLower(a["transactionType"])
	if strings.Contains(tt, "cancel") || strings.Contains(tt, "correct") {
		return store.Execution{}, false
	}
	cat := a["assetCategory"]
	if cat != flexOption && cat != flexStock {
		return store.Execution{}, false
	}
	td, err := time.Parse(flexDayLayout, a["tradeDate"])
	if err != nil {
		return store.Execution{}, false
	}
	d := td.Format(dayLayout)
	if d < from || d > to {
		return store.Execution{}, false
	}
	e := store.Execution{Alias: alias, ExecID: r.TransactionID, SessionDay: d, SecType: "stock", Symbol: a["symbol"],
		Side: map[string]string{"BUY": "BOT", "SELL": "SLD"}[a["buySell"]], Quantity: a["quantity"],
		Price: a["tradePrice"], Currency: a["currency"]}
	if cat == flexOption {
		e.SecType, e.Symbol, e.Strike = typeOption, a["underlyingSymbol"], a["strike"]
		e.Right = map[string]string{"P": "put", "C": "call"}[a["putCall"]]
		if x, err := time.Parse(flexDayLayout, a["expiry"]); err == nil {
			e.Expiry = x.Format(dayLayout)
		}
	}
	for _, k := range []string{"orderTime", "dateTime"} {
		if x, err := time.ParseInLocation(flexTimeLayout, a[k], c.Zone); err == nil {
			e.ExecutedAt = x
			break
		}
	}
	return e, true
}

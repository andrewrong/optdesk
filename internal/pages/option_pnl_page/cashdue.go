package option_pnl_page

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionattrapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// cashDueLines is the "cash due if assigned" lines of one account: every open short put lot (any mark or
// none) goes to Booker.CashIfAssigned with its stored multiplier, and each CashDue becomes one line. A
// refused input is one muted line; a put suspected closed is left out and returned in
// closed; no open put gives nil; any other error is returned. The page adds nothing itself.
// Design: docs/design/option-pnl-totals.md#Decisions (1, 3, 4).
func cashDueLines(ctx context.Context, c Config, alias string, day contracts.Day, idx int, lots []pnlLot) (out []line, closed []string, err error) {
	positions := make([]compute.LedgerPosition, 0, len(lots))
	for _, l := range lots {
		positions = append(positions, l.pos)
	}
	held, closed := c.StillHeld.Apply(ctx, alias, day, positions)
	var puts []optionattrapi.OpenPut
	for _, p := range held {
		if isOpenShortPut(p) {
			puts = append(puts, optionattrapi.OpenPut{Currency: p.Currency, Strike: p.Strike, Multiplier: p.Multiplier, Quantity: p.Quantity})
		}
	}
	if len(puts) == 0 {
		return nil, closed, nil
	}
	prefix := "a" + strconv.Itoa(idx) + "-cash"
	due, err := c.Booker.CashIfAssigned(puts)
	switch {
	case errors.Is(err, optionattrapi.ErrBadInput):
		return []line{mkLine(prefix, cashDueLabelZh, cashDueRefusedZh, "").tone("muted")}, closed, nil
	case err != nil:
		return nil, nil, fmt.Errorf("option_pnl_page: cash due: %w", err)
	}
	out = make([]line, 0, len(due))
	for n, d := range due {
		text := money(d.Cash, d.Currency) + " · " + d.Contracts + cashDueContrZh + strconv.Itoa(d.Lots) + cashDueLotsZh
		l := mkLine(prefix+strconv.Itoa(n), cashDueLabelZh, fit(text), "")
		h := cashDueHintZh
		l.Hint = &h
		out = append(out, l)
	}
	return out, closed, nil
}

func isOpenShortPut(p compute.LedgerPosition) bool {
	return p.Status == statusOpen && strings.ToUpper(p.Right) == "P" && strings.HasPrefix(strings.TrimSpace(p.Quantity), "-")
}

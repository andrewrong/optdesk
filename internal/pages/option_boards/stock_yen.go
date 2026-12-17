package option_boards

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// yenView writes the amounts of a yen stock page: on is true when the page is in yen and has an FX reader. The
// amounts then carry the yen symbol and, when a rate was found, their dollar value.
type yenView struct {
	on   bool
	rate shared.YenRate
}

// yenViewOf reads the USDJPY rate of day for a yen page with an FX reader; any other page gets the plain view.
func yenViewOf(ctx context.Context, c StockConfig, day contracts.Day) (yenView, error) {
	if c.Currency != instrumentclass.CurrencyJPY || c.FX == nil {
		return yenView{}, nil
	}
	r, err := shared.ReadYenRate(ctx, c.FX, day)
	if err != nil {
		return yenView{}, fmt.Errorf("option_boards: %w", err)
	}
	return yenView{on: true, rate: r}, nil
}

// money is amount in yen with its dollar value; an amount that is not a number is returned as stored.
func (v yenView) money(amount string) string {
	s, err := shared.MoneyText(amount, instrumentclass.CurrencyJPY)
	if err != nil {
		return amount
	}
	return v.rate.Annotate(s)
}

// times is a * b as a stored decimal text; a text that is not a number gives the first text unchanged.
func times(a string, b int) string {
	d, err := decimal.NewFromString(a)
	if err != nil {
		return a
	}
	return d.Mul(decimal.NewFromInt(int64(b))).String()
}

// note is the sentence of the notice that names the rate and its day, or says the rate is missing.
func (v yenView) note() string {
	if !v.on {
		return ""
	}
	return ". " + v.rate.Note()
}

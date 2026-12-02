package home_companies

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	barBasis        = "trades"
	barLookbackDays = 14
	dayChangeName   = "day change"
	fiveChangeName  = "5-day change"
)

// changeCells reads the stored daily closes of the row's instrument for the 14 days up to day and
// returns the day change and the five-day change cells. The percent comes from Figures().Moves; this
// file computes nothing. No reader or no Figures gives a no_reader gap, no instrument a no_data gap
// and no PriceBars call; a reader error is returned.
func (c Config) changeCells(ctx context.Context, r Row, day time.Time) (dayCell, fiveCell any, barDay time.Time, err error) {
	if c.Bars == nil || c.Figures == nil {
		return mkGap("no_reader", dayChangeName+": "+noReaderText), mkGap("no_reader", fiveChangeName+": "+noReaderText), time.Time{}, nil
	}
	if r.InstrumentID == 0 {
		return mkGap("no_data", dayChangeName+": no instrument"), mkGap("no_data", fiveChangeName+": no instrument"), time.Time{}, nil
	}
	from := contracts.Day(day.AddDate(0, 0, -barLookbackDays).Format(dayLayout))
	bars, err := c.Bars.PriceBars(ctx, r.InstrumentID, barBasis, from, contracts.Day(day.Format(dayLayout)))
	if err != nil {
		return nil, nil, time.Time{}, fmt.Errorf("home_companies: read price bars of %s: %w", r.Symbol, err)
	}
	in := blockapi.CloseIn{Name: r.Symbol, Symbol: r.Symbol}
	for _, bar := range slices.Backward(bars) {
		in.Closes = append(in.Closes, bar.Close)
		in.Days = append(in.Days, contracts.Day(bar.SessionDay.Format(dayLayout)))
	}
	for _, b := range bars {
		if b.SessionDay.After(barDay) {
			barDay = b.SessionDay.Time
		}
	}
	lines := c.Figures().Moves([]blockapi.CloseIn{in})
	if len(lines) == 0 {
		return mkGap("no_data", dayChangeName+": no figure"), mkGap("no_data", fiveChangeName+": no figure"), barDay, nil
	}
	// The changes are of the newest bar read; when it is not the page day the cell says which day.
	mark := ""
	if !barDay.IsZero() && barDay.Before(day) {
		mark = " · " + barDay.Format("01-02")
	}
	return changeCell(dayChangeName, lines[0].D1, mark), changeCell(fiveChangeName, lines[0].D5, mark), barDay, nil
}

// changeCell copies the compute text of a value as a percent figure, or names the gap reason.
func changeCell(name string, v compute.FigureValue, mark string) any {
	if v.Gap != "" || v.Value == "" {
		return mkGap("no_data", name+": "+strings.ReplaceAll(v.Gap, "_", " "))
	}
	text := v.Value
	if !strings.HasPrefix(text, "-") && !strings.HasPrefix(text, "+") && !isZero(text) {
		text = "+" + text
	}
	text = strings.Replace(text, "-", "\u2212", 1)
	return figure{Kind: "value", Value: json.Number(v.Value), Text: text + "%" + mark, Unit: "percent", Tone: "none"}
}

// isZero reports whether the decimal text has only zero digits.
func isZero(s string) bool {
	return strings.Trim(s, "0.") == ""
}

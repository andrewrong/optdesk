package structures_page

import (
	"encoding/json"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
)

type payoffPoint struct {
	Price json.Number `json:"price"`
	PnL   json.Number `json:"pnl"`
}

type band struct {
	Low  json.Number `json:"low"`
	High json.Number `json:"high"`
	Text string      `json:"text"`
}

type payoffBlock struct {
	Points    []payoffPoint `json:"points"`
	PriceUnit string        `json:"price_unit"`
	PnLUnit   string        `json:"pnl_unit"`
	Spot      usd           `json:"spot"`
	BreakEven any           `json:"break_even"`
	MaxGain   any           `json:"max_gain"`
	MaxLoss   any           `json:"max_loss"`
	Band      band          `json:"band"`
	AriaText  string        `json:"aria_text"`
}

type greekFigure struct {
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
	Unit  string      `json:"unit"`
}

type greekRow struct {
	Label string `json:"label"`
	Cells []any  `json:"cells"`
}

type greeksBlock struct {
	ModelText string     `json:"model_text"`
	Rows      []greekRow `json:"rows"`
}

// breakEvenCaption says which side of the break-even loses (or earns), by the kind of the structure.
func breakEvenCaption(s compute.Structure) string {
	if s.Figures.BreakEven.Gap != "" {
		return captionNoBreakEven
	}
	switch s.Kind {
	case "short_put", "put_spread", "covered_call":
		return captionLosesBelow
	case "naked_call", "call_spread":
		return captionLosesAbove
	case "long_put":
		return captionProfitsBelow
	case "long_call":
		return captionProfitsAbove
	}
	return captionLegByLeg
}

// spotCell is the cached current price of the underlying as a cell.
func (b *builder) spotCell() (usd, bool) {
	if b.spot == nil {
		return usd{}, false
	}
	n, ok := numberLiteral(b.spot.Price)
	return usd{Value: n, Text: priceText(b.spot.Price), Unit: "usd"}, ok
}

// payoff is the expiry payoff of compute with the break-even and the spot; when one of its numbers is a
// gap the block is that gap (the schema has no gap in its place).
func (b *builder) payoff() any {
	s := b.s
	if b.foreign() {
		return mkGap("unsupported_currency")
	}
	if len(s.Payoff) < 2 || len(s.Payoff) > 200 {
		if s.Kind == "other" {
			return mkGap(reasonNoRule)
		}
		return mkGap(reasonNoData)
	}
	be, gain, loss := b.money(s.Figures.BreakEven), b.money(s.Figures.MaxGain), b.money(s.Figures.MaxLoss)
	if s.PayoffWithStock {
		be, gain, loss = coveredExtents(s.Payoff)
	}
	for _, v := range []any{be, gain, loss} {
		if g, ok := v.(gap); ok {
			return g
		}
	}
	spot, ok := b.spotCell()
	if !ok {
		return b.missingQuote()
	}
	pts := make([]payoffPoint, 0, len(s.Payoff))
	for _, p := range s.Payoff {
		price, okP := numberLiteral(p.Price)
		pnl, okL := numberLiteral(p.PnL)
		if !okP || !okL {
			return mkGap(reasonMissing)
		}
		pts = append(pts, payoffPoint{Price: price, PnL: pnl})
	}
	first, last := s.Payoff[0].Price, s.Payoff[len(s.Payoff)-1].Price
	note := ""
	if s.PayoffWithStock {
		note = labelWithStock + labelSep
	}
	return payoffBlock{
		Points: pts, PriceUnit: "usd", PnLUnit: "usd", Spot: spot, BreakEven: be, MaxGain: gain, MaxLoss: loss,
		// compute gives no one-standard-deviation band and optdesk solves no volatility: the band is the
		// range of the chart, and its text says so.
		Band: band{Low: pts[0].Price, High: pts[len(pts)-1].Price,
			Text: note + "Chart price range " + first + " to " + last + ", no volatility input, not a one standard deviation band"},
		AriaText: clip(note + "Payoff at expiry chart, price " + first + " to " + last +
			", breakeven " + s.Figures.BreakEven.Value + ", last price " + spot.Text + b.spotMark()),
	}
}

func (b *builder) greekFig(f compute.FigureValue) any {
	if r := b.reasonOf(f); r != "" {
		return b.note(mkGap(r))
	}
	n, ok := numberLiteral(f.Value)
	if !ok {
		return b.note(mkGap(reasonMissing))
	}
	return greekFigure{Value: n, Text: f.Value, Unit: "greek"}
}

// greekFigFixed is greekFig with the text rounded to places decimals (half away from zero); the value keeps every digit.
func (b *builder) greekFigFixed(f compute.FigureValue, places int32) any {
	fig := b.greekFig(f)
	g, ok := fig.(greekFigure)
	if !ok {
		return fig
	}
	if d, err := decimal.NewFromString(f.Value); err == nil {
		g.Text = d.StringFixed(places)
	}
	return g
}

// quoteOfLeg is the newest quote of the contract of a leg, matched by terms.
func (b *builder) quoteOfLeg(l compute.StructureLeg) compute.StructureQuote {
	var out compute.StructureQuote
	found := false
	for _, q := range b.quotes {
		if q.Underlying == b.s.Underlying && q.Right == l.Right && q.Strike == l.Strike && q.Expiry == l.Expiry &&
			(!found || q.Day >= out.Day) {
			out, found = q, true
		}
	}
	return out
}

func quoteFigure(v string) compute.FigureValue {
	if v == "" {
		return compute.FigureValue{Gap: reasonQuote}
	}
	return compute.FigureValue{Value: v}
}

// greeks is the block of the IBKR model values: one row per leg (per share, as stored) and the total of
// compute (signed, with quantity and multiplier).
func (b *builder) greeks() any {
	s := b.s
	if b.noQuotes {
		return mkGap(reasonNoReader)
	}
	model := "IBKR model value, no quote day"
	if s.Greeks.Day != "" {
		model = "IBKR model value, taken from " + string(s.Greeks.Day)
	}
	rows := []greekRow{}
	for i, l := range s.Legs {
		if i == maxLegs {
			break
		}
		q := b.quoteOfLeg(l)
		rows = append(rows, greekRow{Label: clip(b.legLabel(l) + " per share"), Cells: []any{
			b.greekFigFixed(quoteFigure(q.Delta), 2), b.greekFigFixed(quoteFigure(q.Gamma), 4),
			b.greekFigFixed(quoteFigure(q.Theta), 2), b.greekFigFixed(quoteFigure(q.Vega), 2),
		}})
	}
	g := s.Greeks
	rows = append(rows, greekRow{Label: "Total, with contracts and multiplier", Cells: []any{
		b.greekFig(g.Delta), b.greekFig(g.Gamma), b.greekFig(g.Theta), b.greekFig(g.Vega),
	}})
	if len(rows) < 2 {
		return mkGap(reasonNoData)
	}
	return greeksBlock{ModelText: model, Rows: rows}
}

// coveredExtents gives the break-even, the highest and the lowest point of a curve that includes the
// shares: the chart extents, not a max gain or max loss of the structure (which a covered call has none).
// A curve with no zero crossing or an unreadable point gives gaps.
func coveredExtents(pts []compute.PayoffPoint) (be, gain, loss any) {
	var hi, lo, cross, prevP, prevV *decimal.Decimal
	for _, p := range pts {
		px, err1 := decimal.NewFromString(p.Price)
		v, err2 := decimal.NewFromString(p.PnL)
		if err1 != nil || err2 != nil {
			g := mkGap(reasonMissing)
			return g, g, g
		}
		if hi == nil || v.GreaterThan(*hi) {
			hi = &v
		}
		if lo == nil || v.LessThan(*lo) {
			lo = &v
		}
		if cross == nil && prevV != nil && !prevV.IsZero() && prevV.Sign() != v.Sign() {
			t := prevV.Div(prevV.Sub(v))
			c := prevP.Add(t.Mul(px.Sub(*prevP)))
			cross = &c
		}
		prevP, prevV = &px, &v
	}
	if cross == nil || hi == nil {
		g := mkGap(reasonNoRule)
		return g, g, g
	}
	return decUsd(*cross), decUsd(*hi), decUsd(*lo)
}

func decUsd(d decimal.Decimal) usd {
	t := d.StringFixed(4)
	return usd{Value: json.Number(t), Text: priceText(t), Unit: "usd"}
}

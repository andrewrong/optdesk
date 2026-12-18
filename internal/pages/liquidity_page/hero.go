package liquidity_page

import (
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

// spark is the mini line of a card: the last year of s.
func (b *build) spark(s compute.Series) []dayPoint {
	return points(clip(s, window{Years: 1}.from(b.in.Day)))
}

func card(kind, title, value, note string, p *compute.Point, spark []dayPoint) cardJSON {
	c := cardJSON{Kind: kind, Title: title, Value: value, Note: note, Spark: spark}
	if p != nil {
		d := p.Day
		c.Day = &d
	}
	return c
}

func (b *build) hero() heroJSON {
	state := string(b.in.State.State)
	if state == "" {
		state = string(ls.Unavailable)
	}
	res, spread, hy := b.data["WRBWFRBL"], b.spreadSeries(), b.data["BAMLH0A0HYM2"]
	h := heroJSON{State: state, Footer: heroFooter}
	h.Cards = []cardJSON{b.quantityCard(res), b.priceCard(spread), b.spreadCard(hy)}
	var parts []string
	for _, c := range h.Cards {
		if c.Day != nil {
			parts = append(parts, fmt.Sprintf(zhHero1, c.Title, c.Value, *c.Day))
		}
	}
	h.Headline = fmt.Sprintf(zhHero2, state)
	if len(parts) > 0 {
		h.Headline += strings.Join(parts, zhHero3) + zhHero4
	}
	return h
}

func (b *build) quantityCard(res compute.Series) cardJSON {
	const title = zhQuantityCard1
	p, ok := lastPoint(res)
	if !ok {
		return card("quantity", title, noData, "", nil, []dayPoint{})
	}
	note := zhQuantityCard2 + noData
	if r, ok := lastPoint(b.ratioSeries()); ok {
		note = fmt.Sprintf(zhQuantityCard3, pct1(r.Value), r.Day)
	}
	return card("quantity", title, yi(p.Value), note, &p, b.spark(res))
}

func (b *build) priceCard(spread compute.Series) cardJSON {
	const title = zhPriceCard1
	p, ok := lastPoint(spread)
	if !ok {
		return card("price", title, noData, "", nil, []dayPoint{})
	}
	return card("price", title, bp(p.Value), zhPriceCard2, &p, b.spark(spread))
}

func (b *build) spreadCard(hy compute.Series) cardJSON {
	const title = zhSpreadCard1
	p, ok := lastPoint(hy)
	if !ok {
		return card("spread", title, noData, "", nil, []dayPoint{})
	}
	return card("spread", title, pct2(p.Value), zhSpreadCard2, &p, b.spark(hy))
}

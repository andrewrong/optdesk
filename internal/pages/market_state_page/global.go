package market_state_page

import (
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	globalTitle  = "Global assets"
	globalDayOf  = "Closes of "
	globalNoDay  = "no data yet"
	globalSuffix = "%"
)

type globalRow struct {
	Symbol  string `json:"symbol"`
	Label   string `json:"label"`
	Day     any    `json:"day"`
	FiveDay any    `json:"five_day"`
}

// globalBlock is the global assets block: one row per asset of group proxy. The sector funds are not
// repeated here; the sectors block shows them.
type globalBlock struct {
	Title   string      `json:"title"`
	DayText string      `json:"day_text"`
	Rows    []globalRow `json:"rows"`
}

// globalResult is the block and the data day as text ("" when SPY has no close).
type globalResult struct {
	*globalBlock
	DataDay string
}

func (b globalBlock) gaps() []gap {
	var out []gap
	for _, r := range b.Rows {
		for _, v := range []any{r.Day, r.FiveDay} {
			if g, ok := v.(gap); ok {
				out = append(out, g)
			}
		}
	}
	return out
}

// buildGlobal copies the figures of c.Global over the proxy closes of bars. Without a figure
// function or a bar reader every row is the gap no_reader; the figures are never made up here.
func buildGlobal(c Config, bars barsIn, day contracts.Day) globalResult {
	assets := c.proxies()
	if len(assets) == 0 {
		return globalResult{}
	}
	b := &globalBlock{Title: globalTitle, DayText: globalNoDay, Rows: make([]globalRow, 0, len(assets))}
	if c.Global == nil || !bars.ok || len(bars.proxies) != len(assets) {
		for _, a := range assets {
			g := mkGap(reasonNoReader, a.Label+": "+gapNoReader)
			b.Rows = append(b.Rows, globalRow{Symbol: a.Symbol, Label: a.Label, Day: g, FiveDay: g})
		}
		return globalResult{globalBlock: b}
	}
	res := c.Global().Global(blockapi.GlobalIn{Day: day, Benchmark: bars.bench, Proxies: bars.proxies})
	for i, a := range assets {
		var m blockapi.MoveLine
		if i < len(res.Proxies) {
			m = res.Proxies[i]
		} else {
			m.D1, m.D5 = compute.FigureValue{Gap: reasonNoData}, compute.FigureValue{Gap: reasonNoData}
		}
		b.Rows = append(b.Rows, globalRow{Symbol: a.Symbol, Label: a.Label,
			Day:     moveCell(m.D1, a.Label+" 1-day change"),
			FiveDay: moveCell(m.D5, a.Label+" 5-day change")})
	}
	if res.DataDay != "" {
		b.DayText = globalDayOf + string(res.DataDay)
	}
	return globalResult{globalBlock: b, DataDay: string(res.DataDay)}
}

// moveCell is a percent change as the figure of its decimal text, or the Gap of its reason.
func moveCell(f compute.FigureValue, what string) any {
	if f.Gap != "" {
		return mkGap(f.Gap, reasonText(f.Gap, what))
	}
	return mkFigure(f.Value, signed(f.Value)+globalSuffix, unitPercent, what)
}

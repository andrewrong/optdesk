package structures_page

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/shopspring/decimal"
)

const (
	maxLegs      = 8
	maxFills     = 50
	maxGapsShown = 20
)

// kindGlosses is the gloss that ends the detail subline of a recognised kind; the old kinds have none.
var kindGlosses = map[string]string{
	"put_debit_spread":    glossPutDebitSpread,
	"call_debit_spread":   glossCallDebitSpread,
	"calendar_spread":     glossCalendarSpread,
	"diagonal_spread":     glossDiagonalSpread,
	"long_straddle":       glossLongStraddle,
	"short_straddle":      glossShortStraddle,
	"long_strangle":       glossLongStrangle,
	"short_strangle":      glossShortStrangle,
	"iron_condor":         glossIronCondor,
	"reverse_iron_condor": glossReverseIronCondor,
	"collar":              glossCollar,
}

type tile struct {
	Label   string `json:"label"`
	Figure  any    `json:"figure"`
	Caption string `json:"caption"`
}

type tiles struct {
	PnL       tile `json:"pnl"`
	MaxGain   tile `json:"max_gain"`
	MaxLoss   tile `json:"max_loss"`
	BreakEven tile `json:"break_even"`
}

type legsTotal struct {
	Label string `json:"label"`
	PnL   any    `json:"pnl"`
}

type level struct {
	Name     string `json:"name"`
	Price    usd    `json:"price"`
	Note     string `json:"note"`
	Distance any    `json:"distance"`
}

type detailModel struct {
	Schema        string       `json:"schema"`
	SchemaVersion int          `json:"schema_version"`
	RunID         string       `json:"run_id"`
	BuildID       string       `json:"build_id"`
	Scope         string       `json:"scope"`
	GeneratedAt   string       `json:"generated_at"`
	DataTimes     []sourceTime `json:"data_times"`
	RunStatus     string       `json:"run_status"`
	Title         string       `json:"title"`
	Subline       string       `json:"subline"`
	Sentence      string       `json:"sentence"`
	LegsTitle     string       `json:"legs_title"`
	PayoffTitle   string       `json:"payoff_title"`
	GreeksTitle   string       `json:"greeks_title"`
	LevelsTitle   string       `json:"levels_title"`
	TimelineTitle string       `json:"timeline_title"`
	FillsTitle    string       `json:"fills_title"`
	Tiles         tiles        `json:"tiles"`
	Legs          []any        `json:"legs"`
	LegsTotal     legsTotal    `json:"legs_total"`
	Payoff        any          `json:"payoff"`
	Greeks        any          `json:"greeks"`
	KeyLevels     []level      `json:"key_levels"`
	Timeline      []stage      `json:"timeline"`
	Fills         []fill       `json:"fills"`
	Gaps          []gap        `json:"gaps"`
	Stale         staleLabel   `json:"stale"`
	// OpenCandidates is the judgment of the candidate page when the short legs were opened; absent without a reader.
	OpenCandidates *openCandidates `json:"open_candidates,omitempty"`
}

// newDetail is the page with its fixed text and empty lists; the caller fills the rest.
func newDetail(c Config, alias string, day contracts.Day, at time.Time) (*detailModel, error) {
	dayAt, err := midnight(day, c.Zone)
	if err != nil {
		return nil, fmt.Errorf("structures_page: bad day %q: %w", day, err)
	}
	next, err := shiftDay(day, 1)
	if err != nil {
		return nil, err
	}
	staleAt, err := midnight(next, c.Zone)
	if err != nil {
		return nil, err
	}
	return &detailModel{
		Schema: "structure_detail", SchemaVersion: 3, RunID: c.RunID, BuildID: c.BuildID, Scope: alias,
		GeneratedAt: at.In(c.Zone).Format(time.RFC3339), DataTimes: []sourceTime{{Source: "option_ledger", DataTime: dayAt}},
		RunStatus: "ok", Title: zhText3,
		LegsTitle: zhLegsTitle, PayoffTitle: zhPayoffTitle,
		GreeksTitle: zhGreeksTitle, LevelsTitle: zhLevelsTitle,
		TimelineTitle: zhText4, FillsTitle: zhText5,
		Legs: []any{}, KeyLevels: []level{}, Timeline: []stage{}, Fills: []fill{}, Gaps: []gap{},
		Stale: staleLabel{DataTime: dayAt, StaleAfter: staleAt, Text: zhText6 + string(day)},
	}, nil
}

// buildDetail writes the structure_detail page of structureID. It computes nothing: it reads, calls the two
// rules, finds the structure by id and copies their text.
func buildDetail(ctx context.Context, c Config, alias, structureID string, day contracts.Day, at time.Time) ([]byte, error) {
	if c.Zone == nil {
		return nil, fmt.Errorf("structures_page: nil zone")
	}
	if alias == "" && len(c.Aliases) > 0 {
		alias = c.Aliases[0] // the main alias is the first
	}
	if !slices.Contains(c.Aliases, alias) {
		return nil, fmt.Errorf("structures_page: unknown alias %q", alias)
	}
	vm, err := newDetail(c, alias, day, at)
	if err != nil {
		return nil, err
	}
	if c.Ledger == nil || c.Sessions == nil {
		vm.gapPage("failed", mkGap(reasonNoReader), cannotReadText, structureID)
		return json.Marshal(vm)
	}
	in, _, stocks, closed, err := c.loadIDs(ctx, alias, day)
	if err != nil {
		return nil, err
	}
	res := c.Structures().Evaluate(in, structureParams())
	s, ok := findByID(res, structureID)
	if !ok {
		text, err := c.notOpen(ctx, alias, structureID, day, closed)
		if err != nil {
			return nil, err
		}
		vm.gapPage("partial", gap{Reason: reasonNoData, Text: text}, text, structureID)
		return json.Marshal(vm)
	}
	b := newBuilder(c, s, in)
	if b.spot, err = cachedSpot(ctx, c, s.Underlying); err != nil {
		return nil, err
	}
	b.fill(vm)
	if line := closedNoteOf(s.Underlying, closed); line != "" {
		vm.Sentence = clip(line + "; " + vm.Sentence)
	}
	if vm.OpenCandidates, err = openCandidatesOf(ctx, c, s, b.pos, stocks); err != nil {
		return nil, err
	}
	return json.Marshal(vm)
}

// notOpen is the text of the page of a structure that is not among the held ones. When the ledger still has it
// and legs of its underlying are suspected closed, the text says that; otherwise it says it is not held.
func (c Config) notOpen(ctx context.Context, alias, structureID string, day contracts.Day, closed []string) (string, error) {
	if len(closed) == 0 {
		return notOpenText, nil
	}
	c.StillHeld = nil // c is a copy: evaluate every open leg of the ledger
	in, _, err := c.load(ctx, alias, day)
	if err != nil {
		return "", err
	}
	if s, ok := findByID(c.Structures().Evaluate(in, structureParams()), structureID); ok {
		if line := closedNoteOf(s.Underlying, closed); line != "" {
			return clip(line), nil
		}
	}
	return notOpenText, nil
}

// closedNoteOf is the line about the legs of underlying suspected closed; none gives no line.
func closedNoteOf(underlying string, closed []string) string {
	var of []string
	for _, name := range closed {
		if strings.HasPrefix(name, underlying+" ") {
			of = append(of, name)
		}
	}
	return shared.ClosedNote(of)
}

// findByID is the structure with the id among the recognised ones and the unrecognised ones.
func findByID(res compute.StructureResult, id string) (compute.Structure, bool) {
	for _, list := range [][]compute.Structure{res.Structures, res.Other} {
		if i := slices.IndexFunc(list, func(s compute.Structure) bool { return s.ID == id }); i >= 0 {
			return list[i], true
		}
	}
	return compute.Structure{}, false
}

// gapPage fills the page of a structure that cannot be shown: every block is the one gap.
func (vm *detailModel) gapPage(status string, g gap, sentence, id string) {
	vm.RunStatus, vm.Sentence, vm.Subline = status, sentence, clip(zhText7+id)
	label := func(l string, caption string) tile { return tile{Label: l, Figure: g, Caption: caption} }
	vm.Tiles = tiles{
		PnL: label(zhText8, captionPnL), MaxGain: label(zhText9, captionAtExpiry),
		MaxLoss: label(zhText10, captionAtExpiry), BreakEven: label(zhText11, captionExpiryPrice),
	}
	vm.Legs = []any{g}
	vm.LegsTotal = legsTotal{Label: zhText12, PnL: g}
	vm.Payoff, vm.Greeks = g, g
	vm.Gaps = []gap{g}
}

// builder holds what the blocks of one structure share: the cells, the structure, the ledger pieces by
// position id, the quotes and the gaps met so far.
type builder struct {
	cells
	s      compute.Structure
	pos    map[string]compute.LedgerPosition
	quotes []compute.StructureQuote
	gaps   []gap
	zone   *time.Location
	spot   *shared.CurrentPrice // the cached current price of the underlying; nil when there is none
}

func newBuilder(c Config, s compute.Structure, in compute.StructureInput) *builder {
	b := &builder{noQuotes: c.Eod == nil || c.Terms == nil, s: s, quotes: in.Quotes, zone: c.Zone,
		pos: map[string]compute.LedgerPosition{}}
	for _, p := range in.Positions {
		b.pos[p.PositionID] = p
	}
	return b
}

// note records a gap cell once and passes the cell on.
func (b *builder) note(v any) any {
	if g, ok := v.(gap); ok {
		b.addGap(g)
	}
	return v
}

func (b *builder) addGap(g gap) {
	if len(b.gaps) < maxGapsShown && !slices.Contains(b.gaps, g) {
		b.gaps = append(b.gaps, g)
	}
}

func (b *builder) foreign() bool {
	return b.s.Currency != "" && b.s.Currency != instrumentclass.CurrencyUSD
}

// missingQuote is the gap of a figure that needs a quote.
func (b *builder) missingQuote() gap { return mkGap(b.reasonOf(compute.FigureValue{Gap: reasonQuote})) }

func (b *builder) fill(vm *detailModel) {
	s := b.s
	kind := kindTexts[s.Kind]
	if kind == "" {
		kind = kindOther
	}
	vm.Title = clip(s.Underlying + " " + kind)
	if s.Underlying == "" {
		vm.Title = kind
	}
	expiry := earliestExpiry(s)
	vm.Subline = kind + zhText13 + expiry + zhText14 + s.Alias
	if g := kindGlosses[s.Kind]; g != "" {
		vm.Subline += " · " + g
	}
	vm.Subline = clip(vm.Subline)
	vm.Tiles = tiles{
		PnL:       tile{Label: zhText8, Figure: b.note(b.money(s.Figures.UnrealizedPnL)), Caption: captionPnL},
		MaxGain:   tile{Label: zhText9, Figure: b.note(b.money(s.Figures.MaxGain)), Caption: captionAtExpiry},
		MaxLoss:   tile{Label: zhText10, Figure: b.note(b.maxLossCell(s)), Caption: captionAtExpiry},
		BreakEven: tile{Label: zhText11, Figure: b.note(b.money(s.Figures.BreakEven)), Caption: breakEvenCaption(s)},
	}
	vm.Legs = b.legs()
	vm.LegsTotal = legsTotal{Label: zhText12, PnL: b.note(b.money(s.Figures.UnrealizedPnL))} // the one compute value, not a sum
	vm.Payoff = b.note(b.payoff())
	vm.Greeks = b.note(b.greeks())
	vm.KeyLevels = b.levels()
	vm.Timeline = b.timeline()
	vm.Fills = b.fills()
	vm.Sentence = b.sentence()
	if s.Greeks.Day != "" {
		if t, err := midnight(s.Greeks.Day, b.zone); err == nil {
			vm.DataTimes = append(vm.DataTimes, sourceTime{Source: "option_eod", DataTime: t})
		}
	}
	if b.spot != nil {
		vm.DataTimes = append(vm.DataTimes, sourceTime{Source: "spot_cache", DataTime: b.spot.At.In(b.zone).Format(time.RFC3339)})
	}
	vm.Gaps = append(vm.Gaps, b.gaps...)
	if len(vm.Gaps) > 0 {
		vm.RunStatus = "partial"
	}
}

// sentence is the profit now in words, copied from the tile.
func (b *builder) sentence() string {
	switch v := b.money(b.s.Figures.UnrealizedPnL).(type) {
	case usd:
		return clip(zhText15 + v.Text + zhText16)
	default:
		return zhText17
	}
}

// earliestExpiry is the first expiry among the legs, "-" without legs.
func earliestExpiry(s compute.Structure) string {
	out := "-"
	for i, l := range s.Legs {
		if i == 0 || l.Expiry < out {
			out = l.Expiry
		}
	}
	return out
}

var levelTexts = map[string][2]string{
	"strike":       {zhText18, hintStrike},
	"short_strike": {zhText19, hintShortStrike},
	"long_strike":  {zhText20, hintLongStrike},
	"break_even":   {zhText11, hintBreakEven},
}

// levels are the key levels of compute with their distance, moved two places; a missing quote is a gap.
func (b *builder) levels() []level {
	out := []level{}
	if b.foreign() {
		b.addGap(mkGap("unsupported_currency"))
		return out
	}
	for _, lv := range b.s.Levels {
		price, ok := usdCell(lv.Price)
		if !ok {
			b.addGap(mkGap(reasonMissing))
			continue
		}
		t, known := levelTexts[lv.Name]
		if !known {
			t = [2]string{lv.Name, hintOtherLevel}
		}
		dist := b.levelDistance(lv.Price)
		out = append(out, level{Name: clip(t[0]), Price: price, Note: t[1], Distance: b.note(dist)})
	}
	return out
}

// intText is a decimal text of a whole number within the schema's bound of a quantity.
func intText(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n > 1000 || n < -1000 {
		return 0, false
	}
	return n, true
}

// usdCell is the Usd cell of a stored decimal text that is a JSON number.
func usdCell(text string) (usd, bool) {
	n, ok := numberLiteral(text)
	return usd{Value: n, Text: priceText(text), Unit: "usd"}, ok
}

// amountCell is the Usd cell of a stored decimal text shown as money ("$130.00"); the value stays the stored number.
func amountCell(text string) (usd, bool) {
	n, ok := numberLiteral(text)
	d, err := decimal.NewFromString(text)
	if !ok || err != nil {
		return usd{}, false
	}
	return usd{Value: n, Text: siteMoney(d), Unit: "usd"}, true
}

// priceText is a stored price with at most 2 decimals and no trailing zeros ("2.5", "150").
func priceText(text string) string {
	d, err := decimal.NewFromString(text)
	if err != nil {
		return text
	}
	return d.Round(2).String()
}

// spotMark is the stale mark of the cached price for the aria text, empty for a fresh price.
func (b *builder) spotMark() string {
	if b.spot != nil && b.spot.Stale {
		return " (stale)"
	}
	return ""
}

// levelDistance is (price - spot) / spot from the cached price, as a percent; a gap without a cached price.
func (b *builder) levelDistance(price string) any {
	if b.spot == nil {
		return b.missingQuote()
	}
	p, err1 := decimal.NewFromString(price)
	sp, err2 := decimal.NewFromString(b.spot.Price)
	if err1 != nil || err2 != nil || !sp.IsPositive() {
		return mkGap(reasonMissing)
	}
	text, err := percentText(p.Sub(sp).Div(sp).StringFixed(6))
	if err != nil {
		return mkGap(reasonMissing)
	}
	return text
}

// cachedSpot is the current price of symbol from the one reader; nil without a reader or a cached price.
func cachedSpot(ctx context.Context, c Config, symbol string) (*shared.CurrentPrice, error) {
	if c.CurrentPrice == nil {
		return nil, nil
	}
	p, ok, err := c.CurrentPrice(ctx, symbol)
	if err != nil {
		return nil, fmt.Errorf("structures_page: current price of %s: %w", symbol, err)
	}
	if !ok {
		return nil, nil
	}
	return &p, nil
}

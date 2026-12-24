package option_candidates_page

import (
	"slices"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// overviewView is every contract of the tier view, one group per company in the order of Result.Blocks. The page
// sorts and computes nothing: every order is one the judge gave.
type overviewView struct {
	Companies []overviewCompany `json:"companies"`
	Groups    []overviewGroup   `json:"groups"`
	Texts     overviewTexts     `json:"texts"`
	// DefaultTier is the tier filter the page starts with: "fits" or "all".
	DefaultTier string `json:"default_tier"`
}

// overviewCompany is one line of the company table; Anchor is the company of its block.
type overviewCompany struct {
	Key          string         `json:"key"`
	Ticker       string         `json:"ticker"`
	Verdict      verdictView    `json:"verdict"`
	Spot         string         `json:"spot"`
	BuyPrice     *string        `json:"buy_price"`
	BuySource    *badgeView     `json:"buy_source"`
	SpotVsBuy    *overviewText  `json:"spot_vs_buy"`
	NextEarnings string         `json:"next_earnings"`
	BestYield    *string        `json:"best_yield"`
	Counts       overviewCounts `json:"counts"`
	Anchor       string         `json:"anchor"`
	// Reason is the sentence of a verdict that is not sellable, the one of the company block; null when sellable.
	Reason *string `json:"reason"`
	// The facts of the company strip and block, under their names there, for every company of the overview.
	SpotNote  *string `json:"spot_note"`
	SpotStale bool    `json:"spot_stale"`
	QuoteAt   *string `json:"quote_at"`
	// QuoteShort and QuoteText say where the option quotes came from and when (quotetime.go).
	QuoteShort string `json:"quote_short,omitempty"`
	QuoteText  string `json:"quote_text,omitempty"`
	QuoteEOD   bool   `json:"quote_eod"`
	// HiddenText says how many puts too close to the price are hidden; null when none (putdistance.go).
	HiddenText *string `json:"hidden_text"`
	AllURL     string  `json:"all_url"`
	StockURL   *string `json:"stock_url"` // null when the company has no usable route key
}

type overviewText struct {
	Text string `json:"text"`
	Tone string `json:"tone"`
}

// overviewCounts are the rows of a company in each kind of tier, as whole-number texts.
type overviewCounts struct {
	Fits  string `json:"fits"`
	Check string `json:"check"`
	Wide  string `json:"wide"`
	Grey  string `json:"grey"`
}

type overviewGroup struct {
	Key  string        `json:"key"`
	Rows []overviewRow `json:"rows"`
	// Orders are the row ids sorted three ways, the in-range rows first in each.
	Orders overviewOrders `json:"orders"`
}

type overviewOrders struct {
	Yield     []string `json:"yield"`
	Margin    []string `json:"margin"`
	BelowSpot []string `json:"below_spot"`
}

// overviewRow is one contract with every cell, whatever the by_company layout does with the row.
type overviewRow struct {
	ID        string           `json:"id"`
	Tier      tierBadge        `json:"tier"`
	InRange   bool             `json:"in_range"`
	OutReason *string          `json:"out_reason"` // the fold reason of a row that is not in range
	Contract  overviewContract `json:"contract"`
	Margin    overviewPair     `json:"margin"`
	BelowSpot overviewPair     `json:"below_spot"`
	Premium   overviewPair     `json:"premium"`
	Yield     *string          `json:"yield"`
	Flags     overviewFlags    `json:"flags"`
}

type overviewFlags struct {
	BelowBuy             bool `json:"below_buy"`
	EarningsBeforeExpiry bool `json:"earnings_before_expiry"`
}

type overviewContract struct {
	Strike string `json:"strike"`
	Expiry string `json:"expiry"`
	DTE    string `json:"dte"`
}

type overviewPair struct {
	Main string  `json:"main"`
	Sub  *string `json:"sub"`
}

// overviewViewOf is the overview of the tier view v, whose rows hold every cell; nil when res has no Blocks.
func overviewViewOf(v *tiersView, companies []companyView, res optiontierapi.Result, verdicts map[string]optiontierapi.Verdict,
	rowOf map[string]store.Candidate, oneCompany bool) *overviewView {
	if len(res.Blocks) == 0 {
		return nil
	}
	rows := map[string]overviewRow{}
	ofTier := map[companyKind][]string{}
	for _, t := range v.Tiers {
		tier := tierBadge{ID: t.ID, Word: t.Word, Glyph: overviewGlyphOf(t.ID)}
		for _, r := range t.Rows {
			rows[r.ID] = overviewRowOf(tier, r)
			k := companyKind{r.Company, overviewKindOf(t.ID)}
			ofTier[k] = append(ofTier[k], r.ID)
		}
	}
	strip := make(map[string]companyView, len(companies))
	for _, cv := range companies {
		strip[cv.Key] = cv
	}
	out := &overviewView{
		Companies: make([]overviewCompany, 0, len(res.Blocks)), Groups: make([]overviewGroup, 0, len(res.Blocks)),
	}
	var inRange, all []string // counted by length
	for _, cb := range res.Blocks {
		if cv, ok := strip[cb.Company]; ok {
			out.Companies = append(out.Companies, overviewCompanyOf(cb, cv, ofTier, res.Params))
		}
		g := overviewGroup{Key: cb.Company, Rows: []overviewRow{}, Orders: overviewOrders{
			Margin: append([]string{}, cb.ByMargin...), BelowSpot: append([]string{}, cb.ByBelowSpot...),
		}}
		g.Orders.Yield = append(append([]string{}, cb.InRange...), cb.OutRange...)
		for _, id := range g.Orders.Yield {
			r, ok := rows[id]
			if !ok {
				continue
			}
			r.mark(verdicts[id])
			r.InRange = slices.Contains(cb.InRange, id)
			if code := foldCodeOf(verdicts[id], rowOf[id]); !r.InRange && code != "" {
				r.OutReason = new(foldLabelOf(code, res.Params))
			}
			g.Rows = append(g.Rows, r)
			all = append(all, id)
			if r.InRange {
				inRange = append(inRange, id)
			}
		}
		out.Groups = append(out.Groups, g)
	}
	out.Texts = overviewTextsOf(len(inRange), len(all))
	out.DefaultTier = defaultTierOf(rows, inRange, oneCompany)
	return out
}

// defaultTierOf is "fits" when the whole page has a fitting row in range, else "all".
func defaultTierOf(rows map[string]overviewRow, inRange []string, oneCompany bool) string {
	fits := func(id string) bool { return rows[id].Tier.ID == tierFitsID }
	if !oneCompany && slices.ContainsFunc(inRange, fits) {
		return tierFitsID
	}
	return tierFilterAll
}

// companyKind keys the rows of one company in one kind of tier.
type companyKind struct{ company, kind string }

const (
	tierFilterAll = "all"

	kindFits  = "fits"
	kindCheck = "check"
	kindWide  = "wide"
	kindGrey  = "grey"
)

func overviewKindOf(tier string) string {
	switch tier {
	case tierFitsID:
		return kindFits
	case tierCheckID:
		return kindCheck
	case tierWideLimitID:
		return kindWide
	}
	return kindGrey
}

// overviewCompanyOf is the line of one company from its block and its strip; the counts are the lengths of its
// rows in the tiers.
func overviewCompanyOf(cb optiontierapi.CompanyBlock, cv companyView, ofTier map[companyKind][]string,
	p optiontierapi.Params) overviewCompany {
	spec, ok := verdictSpecs[cb.State]
	if !ok {
		spec = verdictSpecs[optiontierapi.StateBlocked]
	}
	count := func(kind string) string { return strconv.Itoa(len(ofTier[companyKind{cb.Company, kind}])) }
	c := overviewCompany{
		Key: cb.Company, Ticker: cv.Ticker, Verdict: spec, Spot: cv.Spot, BuyPrice: cv.BuyPrice,
		BuySource: cv.SourceBadge, SpotVsBuy: spotVsBuyText(cb.SpotVsBuyPct), NextEarnings: monthDay(cv.NextEarnings),
		Counts:   overviewCounts{Fits: count(kindFits), Check: count(kindCheck), Wide: count(kindWide), Grey: count(kindGrey)},
		Anchor:   cb.Company,
		SpotNote: cv.SpotNote, SpotStale: cv.SpotStale, QuoteAt: cv.QuoteAt, AllURL: allURLOf(cb.Company),
		QuoteShort: cv.quote.short, QuoteText: cv.quote.text, QuoteEOD: cv.quote.eod,
	}
	if u := stockURLOf(cv.Ticker); u != "" {
		c.StockURL = &u
	}
	if spec.ID != optiontierapi.StateSellable {
		c.Reason = new(verdictTextOf(spec.ID, cb, cv, p))
	}
	if cb.BestInRange != "" {
		c.BestYield = new(percentOf(cb.BestInRange))
	}
	return c
}

// percentOf is a percent figure at one decimal with its sign.
func percentOf(text string) string { return minusText(fixedOr(text, 1)) + yieldSuffix }

// spotVsBuyText is "higher N%" (to watch) or "lower N%" (good) from the signed percent; nil without one.
func spotVsBuyText(pct string) *overviewText {
	size, below := strings.CutPrefix(pct, "-")
	whole, ok := fixedText(size, 0)
	if !ok {
		return nil
	}
	if below {
		return &overviewText{Text: zhSpotBelowBuy + whole + yieldSuffix, Tone: toneSuccess}
	}
	return &overviewText{Text: zhSpotAboveBuy + whole + yieldSuffix, Tone: toneWarn}
}

// overviewGlyphOf is the glyph of a tier: Fits, the grey tiers, or a row to look at (Check and the wide spread).
func overviewGlyphOf(tier string) string {
	switch tier {
	case tierFitsID:
		return glyphFits
	case tierCheckID, tierWideLimitID:
		return glyphCheck
	}
	return glyphGrey
}

// mark copies the yield and the two flags of the judge's verdict onto r.
func (r *overviewRow) mark(v optiontierapi.Verdict) {
	r.Flags = overviewFlags{BelowBuy: v.UnderBuy, EarningsBeforeExpiry: v.EarningsBeforeExpiry}
	if v.YieldPct != "" {
		r.Yield = new(percentOf(v.YieldPct))
	}
}

func overviewRowOf(tier tierBadge, r tierRow) overviewRow {
	pair := func(p pairView) overviewPair { return overviewPair{Main: p.Main, Sub: p.Sub} }
	return overviewRow{
		ID: r.ID, Tier: tier,
		Contract:  overviewContract{Strike: r.Contract.Strike, Expiry: monthDay(r.Contract.Expiry), DTE: r.Contract.DTE},
		Margin:    pair(r.Margin),
		BelowSpot: pair(r.BelowSpot),
		Premium:   pair(r.Premium),
	}
}

package main

import (
	"github.com/andrewrong/optdesk/internal/compute/valuationapi"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// Design: docs/design/valuation.md#valuation-wire-us (Decision 13).

// valuationFuncs are the seven compute functions of valuationapi, the real ones from internal/compute/valuation in
// cmd/ot and fakes in a test. One StandardOf serves the figures job and the page.
type valuationFuncs struct {
	StandardOf    valuationapi.StandardOfFunc
	BuildFilings  valuationapi.BuildFilingsFunc
	Band          valuationapi.BandFunc
	ImpliedGrowth valuationapi.ImpliedGrowthFunc
	ReturnAtPrice valuationapi.ReturnAtPriceFunc
	Questions     valuationapi.QuestionsFunc
	Diagnosis     valuationapi.DiagnosisFunc
}

// companiesInputs are the readers of companies_page that entry 24 leaves nil. A nil reader leaves its field of
// the page Config unset, which the page shows as a gap.
type companiesInputs struct {
	Facts   store.FactReader
	Series  store.SeriesReader
	Catalog store.OptionEodCatalog
	Names   store.InstrumentNameReader
	Eod     store.OptionEodReader
	Terms   store.OptionTermsReader
	Stocks  market_state_page.StockIDReader
	Bars    bar.PriceBarReader
	// Price is the one current price reader; nil leaves the Spot of the page unset, a gap. Daily bars are never a
	// current price.
	Price *shared.PriceReader
}

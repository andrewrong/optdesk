package option_candidates_page

import "strconv"

// overviewTexts are every word the overview needs; the front end writes none of its own.
type overviewTexts struct {
	CompaniesTitle string          `json:"companies_title"`
	CompaniesNote  string          `json:"companies_note"`
	ContractsTitle string          `json:"contracts_title"`
	ContractsNote  string          `json:"contracts_note"`
	CompanyColumns []overviewLabel `json:"company_columns"`
	Columns        []overviewLabel `json:"columns"`
	GroupLabels    []overviewLabel `json:"group_labels"`
	ScopeLabels    overviewScopes  `json:"scope_labels"`
	TierLabel      string          `json:"tier_label"`
	TierFilters    []overviewLabel `json:"tier_filters"`
	FlagFilters    []overviewLabel `json:"flag_filters"`
	SortLabel      string          `json:"sort_label"`
	Sorts          []overviewLabel `json:"sorts"`
	EarningsBadge  string          `json:"earnings_badge"`
	OutsideBadge   string          `json:"outside_badge"`
	RangeTitle     string          `json:"range_title"`
	// Range is the bounds of the strategy as the short list states them; empty without a short list.
	Range []overviewBound `json:"range"`
	// QuoteSummary says when the candidates were computed and how many companies use each quote source.
	QuoteSummary string `json:"quote_summary,omitempty"`
}

type overviewLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// overviewScopes are the two words of the range switch, each with its number of rows.
type overviewScopes struct {
	InRange string `json:"in_range"`
	All     string `json:"all"`
}

type overviewBound struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// overviewTextsOf are the texts of an overview with inRange rows in range of all rows.
func overviewTextsOf(inRange, all int) overviewTexts {
	counts := []overviewLabel{{kindFits, tierFitsWord}, {kindCheck, tierCheckWord}, {kindWide, zhOvWide}, {kindGrey, tierGreyView}}
	company := []overviewLabel{
		{"company", zhOvCompany}, {"verdict", zhOvVerdict}, {"spot", zhOvSpot}, {"quote_time", zhOvQuoteTime},
		{"buy_price", zhOvBuyPrice},
		{"spot_vs_buy", zhOvSpotVsBuy}, {"next_earnings", zhOvNextEarnings}, {"best_yield", zhOvBestYield},
	}
	group := []overviewLabel{
		{"spot", zhOvSpot}, {"quote", zhOvQuote}, {"buy_price", zhOvBuyPrice}, {"spot_vs_buy", zhOvSpotVsBuy},
		{"next_earnings", zhOvEarnings}, {"best_yield", zhOvBestYield},
	}
	return overviewTexts{
		CompaniesTitle: zhOvCompaniesTitle, CompaniesNote: zhOvCompaniesNote,
		ContractsTitle: zhOvContractsTitle, ContractsNote: zhOvContractsNote,
		CompanyColumns: append(company, counts...), GroupLabels: append(group, counts...),
		Columns: []overviewLabel{
			{"tier", zhOvTier}, {"strike", zhOvStrike}, {"expiry", zhOvExpiry}, {"margin", zhOvMargin},
			{"below_spot", zhOvBelowSpot}, {"premium", zhOvPremium}, {"yield", zhOvYield}, {"out_reason", zhOvOutReason},
		},
		ScopeLabels: overviewScopes{InRange: zhOvInRangeHead + strconv.Itoa(inRange), All: zhOvAllHead + strconv.Itoa(all)},
		TierLabel:   zhOvTier,
		TierFilters: []overviewLabel{
			{tierFilterAll, zhOvAll}, {tierFitsID, tierFitsWord}, {tierCheckID, tierCheckWord}, {tierWideLimitID, tierWideLimitWord},
		},
		FlagFilters:   []overviewLabel{{"below_buy", zhOvOnlyBelowBuy}, {"earnings_before_expiry", zhOvNoEarnings}},
		SortLabel:     zhOvSortLabel,
		Sorts:         []overviewLabel{{"yield", zhOvYield}, {"margin", zhOvMargin}, {"below_spot", zhOvBelowSpot}},
		EarningsBadge: zhOvEarningsBadge, OutsideBadge: zhOvOutsideBadge, RangeTitle: zhOvRangeTitle,
		Range: []overviewBound{},
	}
}

// setRange copies the bounds the short list states into the texts of v; a nil v or list leaves them empty.
func (v *tiersView) setRange(list *shortListView) {
	if v == nil || v.Overview == nil || list == nil {
		return
	}
	for _, f := range list.Filters {
		v.Overview.Texts.Range = append(v.Overview.Texts.Range, overviewBound{Label: f.Label, Value: f.Value})
	}
}

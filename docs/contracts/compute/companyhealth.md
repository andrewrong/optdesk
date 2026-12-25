# Company health (`internal/compute/companyhealthapi`)

Five aspects of one company, item by item: `pass`, `fail`, `no_data` or `not_applicable`, from published statements and stored prices. An aspect counts `Passed` of `Judged`; `no_data` and `not_applicable` are in neither. The pass lines are in `internal/compute/companyhealth/lines.go`. "Year" is the newest four quarters; "a year ago" is the fourth quarter before the newest.

| aspect | item | passes when |
|---|---|---|
| valuation | price_within_fair_top | price <= the owner's fair top |
| | fcf_yield_vs_treasury | free cash flow of the year / (price x newest diluted shares) >= 10 year yield |
| | neutral_value_vs_price | neutral value of `cashvalue` >= price |
| growth | revenue_yoy, net_income_yoy | above 10 % |
| | revenue_up_each_quarter | each of the newest four quarters above the one before |
| | revenue_yoy_accelerates | revenue growth on a year ago above that of the previous quarter |
| profitability | operating_margin_up | above that of a year ago |
| | return_on_equity | net income of the year / mean equity (now, a year ago) above 15 % |
| | fcf_vs_net_income | free cash flow >= 80 % of net income, both of the year |
| financial_health | fcf_vs_long_term_debt | free cash flow of the year >= long term debt |
| | liabilities_vs_assets | total assets minus equity below half of total assets |
| | cash_vs_long_term_debt | cash >= long term debt |
| | current_assets_vs_liabilities | always `no_data`: not stored |
| shareholder_returns | fcf_vs_payout | free cash flow of the year >= dividends plus buybacks |
| | diluted_shares_down | newest diluted shares below a year ago |
| | dividend_not_lower | newest dividend >= that of a year ago |

**No data.** `Reason` names the first thing lacking. A quarter counts only while no quarter end is missing between it and the newest. A divisor that is not positive (net income or revenue a year ago, equity, total assets, shares) is no data, and so is `fcf_vs_net_income` when the net income of the year is not positive: a share of it means nothing. A share basis change in the five newest quarters (a `share_basis_changed` cell, or successive counts more than 50 % apart) makes `diluted_shares_down` no data. An absent SIC makes the items below no data. A fourth quarter carries no diluted shares, so the yield and the share item are then no data.

**Not applicable.** For SIC 6000 to 6799: the yield, the neutral value, `fcf_vs_net_income`, `fcf_vs_payout` and all of financial_health. For a company with no dividend in any quarter of the input: `dividend_not_lower`, and its payout is buybacks alone.

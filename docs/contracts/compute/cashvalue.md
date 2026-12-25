# Cash value (`internal/compute/cashvalueapi`)

Per share value from the last four quarters of free cash flow (operating cash flow minus capex, stock pay not deducted), and the first year growth the price implies. No analyst forecast. It is separate from the reverse calculation of `internal/compute/valuation`.

**Model.** Growth is g in year 1 and falls in a straight line to 3% in year 10, then 3% for ever; flows are discounted at each year end at 10% and divided by the diluted shares of the newest quarter. Neutral g is the three year average revenue growth (last four quarters over the four that end 12 quarters before), held within 3% to 12%; conservative is g minus 7 points, at least 0; optimistic is g plus 8 points. The neutral value is also given at 9% and 11%. The implied g is searched within -20% to 100%; outside it the state is `above_range` or `below_range` and there is no number. The constants are `cashvalue.DefaultParams`.

**Refusals.** One reason and no number: `financial_sic` (SIC 6000 to 6799), `non_positive_fcf`, `too_few_quarters` (under 16), `missing_cell` (also an absent SIC or a gap between quarter ends; `Detail` names it), `share_basis_changed`, `bad_price`, `bad_params`.

**Share basis.** Checked on the four quarters whose cash is used: a `share_basis_changed` cell, or two successive share counts more than 50% apart (a Q4 without a count is stepped over). Older quarters may carry counts from before a split.

**Q4.** `companydata` gives no diluted shares for a fourth quarter, so while the newest quarter is a Q4 the answer is `missing_cell` / `shares_diluted`.

# Sector trend (`internal/compute/sectortrendapi`)

Each sector fund against SPY by calendar week (Monday to Sunday), from daily closes and a cut-off day. Gaps are the fund's percent change minus SPY's, in points, 1 place half-even; states, bands and order use the unrounded values.

**Weeks.** The end of a week is the last day in it, up to the cut-off day, on which SPY has a close. Thirteen ends give twelve weeks. A week is `Open` while its end is before Friday and the cut-off day is before its Saturday (there is no calendar here).

**Fund.** `Near` is the change over the last four weeks, `Earlier` over the eight before; both over the whole span. Each cell is one week, with a band: `strong_3_up` (>= 3), `strong_1_3` (>= 1), `flat` (size below 1), `weak_1_3` (above -3), `weak_3_up`.

| state | near | earlier |
|---|---|---|
| turning_up | >= 1 | < 0 |
| rising | >= 1 | >= 0 |
| unclear | size below 1 | any |
| turning_down | <= -1 | >= 0 |
| falling | <= -1 | < 0 |

Funds are listed in that order of state, inside a state by the size of `Near`, greatest first. `Previous` is the state without SPY's newest close day up to the cut-off day, and `Changed` that it differs; both are empty and false where the closes do not reach back far enough.

**Left out.** A fund needs a positive close on all thirteen ends: `missing_input` with the newest day lacking, `no_input` when it has no close at all. It is not ranked and changes no other fund. SPY without closes is `no_input`, with fewer than thirteen ends `short_history`, without a positive close on one of them `missing_input`.

The closes are trade prices without dividends.

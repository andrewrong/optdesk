# ot job `compute_figures_jp`

Order: 71

The XTKS instance of `compute_figures` (R-optdesk-188). It is built by the same family code as `compute_figures` from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 20m. It computes only the figures of the Tokyo names (the underlyings whose instrument is Tokyo-listed and the valuation entries of Tokyo issuers). The market-wide series (FRED, the volatility ratios, the US index technicals, the ease) stay in `compute_figures`. It follows `option_eod_jp`. Lines, left-out rules and the window are those of `compute_figures` (`docs/contracts/ot/jobs/compute_figures.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-188; the family is registered at order 71.

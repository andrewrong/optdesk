# ot job `data_check_jp`

Order: 241

The XTKS instance of `data_check` (R-optdesk-188). It is built by the same family code as `data_check` from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 120m. It judges the datasets expected under the XTKS calendar and runs the rules that read per-market data (capture gap, plan absent, unclosed gap, earnings coverage, bar shape). The account-level and cross-market datasets and the other rules stay in `data_check`, so a finding is stored and announced once. It follows `book_risk_jp` and `recon_bars_jp`. Lines, left-out rules and the window are those of `data_check` (`docs/contracts/ot/jobs/data_check.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-188; the family is registered at order 241.

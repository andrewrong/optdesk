# ot job `iv_history_jp`

Order: 151

The XTKS instance of `iv_history`. It is built by the same family code as `iv_history` (`ivHistoryFamily` in `cmd/ot/wire_ivhistory.go`) from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 10m. It collects the Japanese followed stocks and N225 after the Tokyo close, and never stores today's value before it (the job holds a stored ok value, so an early value would stay). A name whose bar of the day IBKR has not published yet is stored as missing and asked again on the retry of the day; the other names are not held back. `compute_figures_jp` runs after it. `iv_history` keeps the US stocks, ETFs and US indexes and the job id of the history. Lines and left-out rules are those of `iv_history` (`docs/contracts/ot/jobs/iv_history.md`).

## Version

v1: introduced with R-optdesk-209; the family is registered at order 151.

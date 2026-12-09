# ot job `earnings_refresh_jp`

Order: 91

The XTKS instance of `earnings_refresh` (R-optdesk-187). It is built by the same family code as `earnings_refresh` (`earningsFamily` in `cmd/ot/wire_earnings.go`) from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 30m. It fetches only the J-Quants source and writes rows only for the Tokyo names, so it makes no Alpha Vantage request and no `unsupported` row for a US name; `earnings_refresh` keeps the US names and the job id of the history. Lines, left-out rules and the window are those of `earnings_refresh` (`docs/contracts/ot/jobs/earnings_refresh.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-187; the family is registered at order 91.

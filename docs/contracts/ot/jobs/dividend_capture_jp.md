# ot job `dividend_capture_jp`

Order: 41

The XTKS instance of `dividend_capture` (R-optdesk-187). It is built by the same family code as `dividend_capture` (`dividendFamily` in `cmd/ot/wire_dividend.go`) from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 30m. It asks the reference client only for the Tokyo names and writes rows only for them; `dividend_capture` keeps the US names and the job id of the history. Lines, left-out rules and the window are those of `dividend_capture` (`docs/contracts/ot/jobs/dividend_capture.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-187; the family is registered at order 41.

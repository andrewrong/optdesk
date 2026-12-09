# ot job `recon_bars_jp`

Order: 231

The XTKS instance of `recon_bars` (R-optdesk-186). It is built by the same family code as `recon_bars` (`reconBarsFamily` in `cmd/ot/wire_reconbars.go`) from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 30m. It compares only the pairs of the Tokyo market; `recon_bars` keeps the other pairs and the job id of the history. Lines, left-out rules and the window are those of `recon_bars` (`docs/contracts/ot/jobs/recon_bars.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-186; the family is registered at order 231.

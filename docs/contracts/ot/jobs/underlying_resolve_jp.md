# ot job `underlying_resolve_jp`

Order: 201

The XTKS instance of `underlying_resolve` (R-optdesk-186). It is built by the same family code as `underlying_resolve` (`underlyingResolveFamily` in `cmd/ot/wire_underlying.go`) from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 45m. It settles only the pending names of the Tokyo market; `underlying_resolve` keeps the other names and the job id of the history. Lines and left-out rules are those of `underlying_resolve` (`docs/contracts/ot/jobs/underlying_resolve.md`).

## Version

v1: introduced with R-optdesk-186; the family is registered at order 201.

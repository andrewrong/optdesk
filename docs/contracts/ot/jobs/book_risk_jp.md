# ot job `book_risk_jp`

Order: 211

The XTKS instance of `book_risk` (R-optdesk-188). It is built by the same family code as `book_risk` from the declaration in `cmd/ot/market_instances.go`: calendar XTKS, anchor `session_close`, offset 45m. It loads the whole book of every account and rewrites the one whole-book result after the Tokyo close; it does not split the result. A market that is closed that day is not a missing input: its names keep the latest stored close within the mark age, counted in the session days of both markets. It follows `option_candidates_jp` and `position_marks_jp`. Lines, left-out rules and the window are those of `book_risk` (`docs/contracts/ot/jobs/book_risk.md`). A holiday, a running or a failed upstream of one market does not delay the other: the instances have their own locks, ledger keys and gaps.

## Version

v1: introduced with R-optdesk-188; the family is registered at order 211.

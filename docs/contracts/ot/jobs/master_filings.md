# ot job `master_filings`

Order: 300

Family file: `cmd/ot/wire_masterfilings.go`; registered with `registerJob` in an `init()` (`cmd/ot/jobreg.go`). The common rules of every job are in `docs/contracts/ot.md`. The job itself is `internal/jobs/masterfilings` (see `docs/contracts/jobs/master_filings.md`).

## Key and reading

The job carries the 13F filings of the managers of the embedded roster (`internal/compute/masterroster`) into `masters.filing`, `masters.filing_manager` and `masters.holding`. The source is `sec.NewThirteenF` over `https://data.sec.gov` (submissions) and `https://www.sec.gov` (filing folders). `ot` turns the roster into the job's `[]masterfilings.Manager`, because a job may not import a compute implementation package.

## Lines it reads

- `OT_PG_DSN_FUNDAMENTAL`: the filing store, opened with `store/thirteenfpg.Open` (role `ot_w_fundamental`).
- `SEC_USER_AGENT`: the user agent of the SEC requests, the same line as `fundamentals`; never printed.

## Left out

- A missing `OT_PG_DSN_FUNDAMENTAL` or `SEC_USER_AGENT` leaves only this job out, with one log line `job left out` naming `master_filings` and the line (`... is not set`); `ot scheduler` also records it as `not_wired` with the name of the line.
- Absent for a deps without the `masterfilings` ext deps.

## Notes

The job is an any-day row of the job console with Force: whatever day is asked, it fetches what is not saved yet. It is in the fixed no-ledger list of the data health page. The first run fetches about 600 SEC documents; a run that does not finish goes on the next time.

## Version

v1: new family `master_filings`.

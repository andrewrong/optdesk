# master_filings

## master_filings

- `masterfilings.NewMasterFilingsFunc(sources.ThirteenFSource, masterfilings.Store, []masterfilings.Manager, clock.Clock, *slog.Logger)` (implemented by `internal/jobs/masterfilings.New`) builds the job `master_filings`. A nil source, store or clock, or no manager, is a constructor error; a nil logger logs nowhere. `Store` is `thirteenf.Writer` and `thirteenf.Reader`.
- `job.toml`, embedded: `version`, `id`, a `[window]` table (`rule = "after_close"`, `calendar = "XNYS"`, `lateness_hours = 96`) and a `[schedule]` table (calendar `XNYS`, anchor `time`, zone `America/New_York`, offset `8h30m`, `run_bound` `40m`, not restart-sensitive).
- `Plan(day)` gives one key `{masters.filing, cik:<CIK padded to 10 digits>}` per CIK of the chains, sorted.
- `Run(day, keys)`, for each key: `ListFilings`, keep the filings with a report period on or after 2023-12-31 and inside the periods of the chain link, drop the accessions `Reader.Filings` already has, then `FetchFiling` and `SaveFiling` the rest, oldest filing day first. Amendments and 13F-NT are kept like any other. The filing is saved as filed, under the CIK of the link.
- A cover whose filer name does not hold the link's `name_match` (any case) is not saved and fails the CIK (`Permanent`).
- A filing that cannot be fetched or parsed does not stop its CIK: the other filings are still fetched and saved, and the CIK fails with an error naming every such accession. A failure to list or to read or save the store, or a filer of another name, stops the CIK at once. A cancelled context ends the fetching.
- A `Note` of a fetched filing is logged as a warning with the CIK and the accession; it is not a failure.
- A failing CIK keeps what it saved and does not stop the others. The error names every failed key and is `Retryable` when one failure is. An untyped source error is `Permanent`, a typed one keeps its kind, an untyped store error is `Retryable`. The next run goes on from what is missing.
- `Returned` is the listed filings in range, `Usable` those of them that are saved. The job answers its postcondition with true, so a run without error marks the key even when there is nothing new.
- One log line per CIK holds the counts `listed`, `new` and `skipped`.
- v1: `master_filings`, manifest version 1.

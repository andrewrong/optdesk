# coverage: days before a (dataset, subject) existed are not gaps (R-optdesk-22 / S1 findings)

Date: 2026-11-30. Read-only investigation; no code changed.

## What the 7 keys are

- Dataset `candidates.option_candidate`, subject keys `edinet:<code>` (7 JP stock issuers). They are planned by job `option_candidates_jp` (`internal/jobs/optioncandidates/jp.go` `jpJob.Plan`: one key per JP STK watch entry, subject = issuer). The job was added 2026-11-19 (#3164); the US job `option_candidates` plans `cik:` keys only.
- Plan takes the *current* watch list and no day-dependent enable date, so for any day it returns the 7 keys.

## How they got into days 10-16..11-10

`Reconcile` walks only days after the cursor, so those days were planned before the JP job existed and hold no edinet keys. They enter in two ways, both from the current plan:

1. `reconcile.backfillPlan` -> `addedKeys` (`internal/runner/reconcile/backfill.go`): any console/catch-up request for the day adds every plan key the stored plan lacks (Decision 8) and `PutExpected`s them. A request for the US `option_candidates` job is enough.
2. `jobconsole_turn.planned` -> `PlanDay` when a day has no keys.

Once stored, `rd.coverage_day_r1` (0051) counts a key with no `ops.capture_present` row as `missing`. The JP job cannot rebuild a past day's option chain (input lost), so the key never becomes present and stays `missing`.

## Who re-runs them daily

`cmd/ot/catchup.go` `catchUpPass` (every 30 min) -> `repairCells` -> `data_health_page.GapDays` (cells in not_run/missing/expired with a repair button). `data_health_page.applyDataset` gives a cell whose missing keys are all `edinet:` the verdict of the XTKS job, so it gets a button. `dropTaken` only dedupes per (job, day) per New York calendar day, so each gap day is requested once per day, forever: 18 days x daily = the observed load. The same cells feed `datacheck` rule `capture_gap` and the page.

## Decision: "not applicable before enablement" (not "give up after N")

- N-attempts needs new state (an attempt counter) and a table/column, which the boundaries forbid; the counter would also reset-proof nothing for new real gaps and leaves the page showing the days as gaps.
- The truth is that the key did not exist before its job did, so the cell state should say so. This fits a pure view change (`CREATE OR REPLACE VIEW rd.coverage_day_r1`, no table change), and every reader (page, catch-up, repair, datacheck) follows because they all read the view.

## Guidance for S2

- Do not derive the enable day from `capture_expected_key`, `dataset_window` or `capture_run`: backfill writes all three for old days. Derive it from `ops.capture_present`: first_day(dataset, subject) = min(session_day) over its present rows (backfill of old days never marks present for these keys). Days before first_day are `n/a` and excluded from `keys` and `missing`. A key with no present row yet keeps today's behaviour (counts as missing), so a new key that never succeeded is still a visible gap.
- Known trade-off: a real failure on the very first days of a key, before its first success, is hidden. Acceptable; first success is the enable evidence.
- `n/a` must not count in `Keys == OK+NoValue+Expired+Missing`; either drop those keys from the count (preferred, keeps Cell invariant and `capture_gap` unchanged) or add a column and a Cell field. A cell whose keys are all n/a disappears, like a day with no plan (`not_run`); check that `not_run` does not become a gap with a repair button for these days (data_health_page `GapDays` counts not_run), or the catch-up would still request them.

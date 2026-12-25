# Data completeness: the gap is computed from the store, not read from a ledger flag

Author: the optdesk designer
Owner approved: (pending)
Date: 2026-12-02
Requirement: R-optdesk-72. This file is step S1; the steps S2 to S7 implement what it says, in the order of Decision 9.

## Goal

A dataset is complete when its store has every expected observation, whatever the ledger says. A ledger `present` flag can be wrong (an expired or `no_value` key whose data the source later published stays "done"); the store cannot. So: one pure function says what is missing, and catch-up, the repair button, `ot backfill` and the pages all use it.

## Decisions

1. **One definition.** Observation day, data date, valid value, currency, account scope and time zone are defined in `docs/GLOSSARY.md` ("Data completeness") and in the package `internal/store/completeness`. Other layers import the types and write none. `TestSingleDefinition` walks `internal/` and `cmd/` and fails when a type of those names is declared anywhere else. (The package lives under `internal/store` because `internal/store/api.go` is at its ceiling and `internal/coverage` is in no module row; `scripts/arch` belongs to another module, so the test stands in for an arch rule.)
2. **Contract.** A dataset declares `Expected` (calendar × frequency × subjects, with a contract start day and, per subject, an opening and closing day), `Valid` (default: status ok, non-empty value) and `Fetch` (source, by observation period or run day, backfillable or present-only). `Contract.Validate` rejects a contract with no start day, so a gap is never unbounded.
3. **Gap function.** `Gaps(contract, asOf, stored)` returns `ExpectedKeys` minus the keys that have a valid row of any source. It reads no ledger. Each gap has a state: `pending` (inside the maximum publish lag), `overdue` (past it, no proof of absence) or `abandoned` (past it, with `source_absent` evidence). `Requestable()` is false only for `abandoned`.
4. **Maximum publish lag.** Contract field `MaxPublishLag`; unset means the default of the contract's class (`DefaultMaxPublishLag`): FRED daily 5 business days after the observation day; FRED weekly 10 business days; FRED monthly 5 business days after the release date, or 60 days after the month end with no release calendar; bars (US and JP) 3 sessions; IBKR gateway snapshot 1 session; Flex 3 sessions; option EOD 3 sessions; a derived dataset takes the lag of its latest input. Before the lag a key is only retried.
5. **Giving up.** (owner, 2026-12-25; docs/contracts/store/workitem.md) An explicit "no data" is not a failure. When a later day has a value, two such answers at least 24 hours apart make the day `confirmed_none`. When no later day has one, the day is asked again after 4 hours, and weekly once 5 days have passed since the first answer. Errors wait 1 hour, 4 hours, 1 day, and the fourth in a row makes the item `given_up`; a disconnected source counts nothing. A valid value completes the item from any state, and a manual ask reopens `confirmed_none` or `given_up`. These waits are trial values.
6. **Several sources.** Raw observations are stored per source; the key of a gap has no source, so a valid row of the gateway or of Flex completes it (S2 stores them; Gaps already counts any source).
7. **One work ledger.** (owner, 2026-12-25) `ops.work_item` has one row per (dataset, subject, day) with its state, completion included (`done`, `confirmed_none`, `given_up`), count, next time, deadline and the source's words. A finished item is not touched again, and a restart reads only this ledger. `fred_series` and `iv_history` run by it (R-optdesk-440): until each is moved to it, the older ledgers stay as they are and `Gaps` keeps the `source_absent` rule of its package.
8. **Layers.** Collection writes raw observations and does not judge completeness; the store is the single fact; compute marks outputs dirty by input fingerprint (S6); pages read the store and `Gaps` and show the data date (S4).
9. **Order.** FRED daily and monthly series first (S5), then bars, compute, accounts (the gateway and Flex), the rest. Monthly series are fetched by observation period so history can be backfilled.

## FRED migration (S5)

- `fredseries.Contracts()` declares the daily, weekly (NFCI, STLFSI4: observed on Friday) and monthly series of `job.toml` as contracts of dataset `obs.series_point`, from `contract_start`, default lags of their class. The Wednesday weekly series, DFEDTARU, DFEDTARL and A191RL1Q225SBEA have no contract (the Wednesday ones until a contract can name the weekday); their runs keep the ledger and the daily refetch alone fills their holes (R-optdesk-389).
- The job writes each fetched point as a raw observation of source `fred`, and a `source_absent` row (evidence: the fetched range) for each expected day of the range that has no valued point; an empty answer writes none. A series is fetched from its oldest gap, so monthly series (plain before: run day only) are fetched by observation period and history is backfilled.
- `ot reopen-gaps [--dry-run]` copies the valued points of the series store into the observation store, computes the gaps and posts one forced `fred_series` request per newest gap day of a series. A key the old ledger closed as expired or no_value has no value in the store, so it is a gap again. It is idempotent: raw rows upsert by key and source, and a queued request is answered `existing`.

## Not done in S1

The package has no store, ledger or page code. The existing `present` paths (`runkey.go`, `backfill_force.go`) are unchanged until S3.

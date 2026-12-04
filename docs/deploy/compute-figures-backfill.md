# One-off backfill of market.rv20 and market.iv_rv20 from 2026-11-27

Since 2026-11-27 the readings `market.rv20` and `market.iv_rv20` of SPX, NDX and RUT were stored as
`missing_input` at rev 1 and never recomputed. From this change on a key whose reading is stored as
`missing_input` is not done (the run ends Retryable, the key stays open) and a later run recomputes the
missing days of the same subject when the input has arrived, with no limit in sessions. The days already
stored need one forced run each. This runbook is the owner's step; the change itself runs nothing against
production.

## Command

Run once per session day from 2026-11-27 to the last session day, after the build with this change runs
in the scheduler:

```sh
for day in 2026-11-27 2026-11-30 2026-12-01 2026-12-02 2026-12-03 2026-12-04; do
  ot backfill --day "$day" --job compute_figures --force
done
```

`--force` re-runs the keys of the job that are already present (`runner.BackfillOptions.Force`,
`internal/runner/reconcile/backfill_force.go`) and runs the open ones as usual. The job runs all its keys
of the day; keys whose inputs are unchanged are skipped by the store (equal rows write no new rev), so
the visible effect is a new rev of `market.rv20` and `market.iv_rv20` of SPX, NDX and RUT for each day
whose inputs are now in the store. Add the session days after 2026-12-04 up to the day of the run.

## Check

For each day, the newest rev of `market.rv20|underlying|SPX` (and NDX, RUT) and of
`market.iv_rv20|underlying|SPX` (and NDX, RUT) is `ok`. A day whose bar or FRED point is still absent
stays `missing_input`; the scheduler retries it by its usual cap.

The test `TestForceBackfillCoversIndexRv20FromNov27` (`internal/jobs/computefigures`) runs this call for
each day through the real reconciler.

## Note: broker_silent

A backfill call stops a job after three keys in a row end Retryable (`broker_silent`,
`internal/runner/reconcile/backfill_unanswered.go`). A key stored as `missing_input` ends Retryable, so a day
with many still-missing readings before `market.rv20` in key order can leave the rest `not_reached`. The
keys sort by subject key, and `market.iv_rv20` and `market.rv20` come early. If a day reports keys
`not_reached` with `broker_silent`, run the day again once the inputs it lacks are stored.

# ot job `spot_refresh_jp`

Order: 260

Family file: `cmd/ot/wire_spotrefresh.go`; registered with `registerJob` in an `init()` (`cmd/ot/jobreg.go`), one family per `[[market]]` of `internal/jobs/spotrefresh/job.toml`. The common rules of every job are in `docs/contracts/ot.md`.

## What it does

Keeps one row per instrument in `obs.spot_price`: the last traded price of every active stock, ETF and index of the watch list that `instrumentclass` places in JP. A round runs at each minute of the JP session (XTKS, 09:00 to 15:30 with the lunch break 11:30 to 12:30 left out, Tokyo time) and once one minute after the close, which stores the closing price. Outside that the job asks the broker nothing and the cache is not changed. A symbol that answers without a last price keeps its row. A round holds at most `line_cap` market-data lines at once, rounds of the market never overlap (a slot due while one runs is skipped) and a round stops asking after `round_seconds`. No run record or log line per symbol is written. The job does not use `--live-quotes`.

## Window

None of its own (`ot` passes the zero `runner.WindowRule{}`). The scheduler starts the job every minute from the session open (`runner.Repeated`); each slot is a key held until its instant (`runner.KeyDue`).

## Lines it reads

- `OT_PG_DSN_QUOTE_SNAPSHOT`: the writer store (role of the quote jobs; INSERT and UPDATE on `obs.spot_price`).
- `OT_PG_DSN_MASTER`: the instrument store.
- `OT_PG_DSN_RUNNER`: the stored watch list.
- The broker socket `$OT_HOME/run/ibkr.sock`.

## Left out

- A failed broker dial at start: `broker is not reachable` (`startOff`); the probe brings the job back.
- Without the quote snapshot store or the stored list the family is left out with one log line.

## Version

v1: new.

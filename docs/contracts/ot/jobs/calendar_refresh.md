# ot job `calendar_refresh`

Order: 80

Family file: `cmd/ot/wire_calendar.go`; registered with `registerJob` in an `init()` (`cmd/ot/jobreg.go`). The common rules of every job are in `docs/contracts/ot.md`.

## Window

The job states its own window through `runner.Windowed`; `ot` passes the zero `runner.WindowRule{}` (see `docs/contracts/jobs.md` for the job). `calendar_refresh` is never left out.

## Lines it reads

- `OT_PG_DSN_LOADER`: the only line of the store it opens (role `ot_loader`).
- `OT_CALENDAR_SOCKET` (optional): the Unix socket of the pyside `CalendarService`; empty means the broker socket `$OT_HOME/run/ibkr.sock`. The session source is `grpcbroker.NewCalendarSource`: lazy, one dial, one `SessionDays` call and a close per run. Building the job reads no file of pyside and dials nothing, so the scheduler starts from a release with only `bin/ot`.

## Left out

- Never left out.

## Notes

When pyside cannot be reached (dial, call or deadline) the run fails with a Retryable error, goes through the retry and backoff of the job, logs one `run failed` line (step `read_source`), and the scheduler keeps running with the rows already stored. Each changed day is logged as `calendar change` (`status` carries day, before and after).

## Version

v6: introduced as the fifth job; moved to its own document with the job registry (no behaviour change).

v7: the session days come from the pyside gRPC method `ibkr.v1.CalendarService/SessionDays` instead of a `uv run` child process; the lines `OT_CALENDAR_UV` and `OT_CALENDAR_PROJECT` are gone.

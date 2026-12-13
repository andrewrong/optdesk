# ot sources check: fetch again, compare with the store, write nothing

Author: coder of R-optdesk-228
Owner approved: (pending)

`run-once --dry-run` fetches broker jobs into memory and compares nothing, and it does not cover FRED or yfinance.
`ot sources check` fetches one dataset for one day again, through the same route as the production job, and compares
the rows with the ones in the database.

## Use

    ot sources check <price_bar|fx_rate|series_point> <YYYY-MM-DD> [--subject <id>]

- `--subject` limits the check to one key of the job's plan: a symbol (`price_bar`), a pair such as `USDJPY`
  (`fx_rate`), or a series id such as `SOFR` (`series_point`).
- Exit code 0: no difference (the line says how many rows were compared). Exit code 1: at least one difference.
  Exit code 2: a fetch failed, or the check could not start (a store, the source order file, a missing job).
- One line per difference, in the order of the key:
  - `missing <key> fetched <values>`: the source gave a row the store does not have;
  - `extra <key> stored <values>`: the store has a row the source did not give now;
  - `differs <key> stored <values> fetched <values>`: both have it; a value, the source or (for `price_bar`) the
    basis is not the same. The basis (`trades`, `adjusted_last`) is part of the key of a bar, the source is part of
    the values of every row.
- A failure line names the job, the key and the error, which names the source that failed.

## What it does

The check calls the production wiring (`withWiring`): the same jobs, the source order file
(`ot sources show`), the identifier table (`master.instrument_identifier`) and the same history, FRED and NY Fed
sources. Only the stores differ (`cmd/ot/sources_check_capture.go`):

- the bar store and the series store read the real tables and keep every write in memory (insert, upsert,
  replace, the fill of the second source, the intraday upsert);
- the instrument store finds an instrument by its identifier and never creates one or records a con id; an identifier
  the table does not hold is a failure naming it;
- the raw observation store of `fred_series` is not opened;
- no run is registered in the ledger and no later job is triggered.

The requests to the sources are those of one normal run of the planned keys for that day (the limits of the sources
apply as they do in production). A key that production would write for another day is not compared: only rows of
the given day are (session day, rate day, observation date).

## Tolerance

Two numbers are the same value when they differ by no more than:

| dataset | field | tolerance |
|---|---|---|
| price_bar | open, high, low, close | half the smallest price step: 0.005 for USD and other currencies, 0.05 for JPY |
| price_bar | volume | none (equal text) |
| fx_rate | rate | 0.00005, half a unit of the fourth decimal (the precision of H.10; the IB midpoint has five) |
| series_point | value | half a unit of the last published digit: the finer of the two values, at most six digits |
| series_point | status | none |

A difference of one whole step is a difference. The source is compared as text.

## Typical investigation

1. A number on a page looks wrong.
2. `ot sources show`: which source order and which identifiers the job has for that instrument or series.
3. `ot sources check <dataset> <day> --subject <key>`:
   - `differs`: the store and the source disagree; the line gives both values and both sources;
   - `missing`: the job did not store a row the source has (a gap);
   - `extra`: the store holds a row the source no longer gives (a restated or removed day);
   - exit 2: the source that failed is in the line; fix that first.
4. Repair with the job (`ot run-once --job ...` or backfill), not with this command.

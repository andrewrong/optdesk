# source order: where to look and how to change it

Author: coder of R-optdesk-226
Owner approved: (pending)

One file decides which source a job asks, in which order, and which source wins when two store the same key.
It replaces `internal/store/shared/source_rank.toml` (write priority only) and the routes that were written in code
(`barsrefresh` routeOf, `fxrefresh` checkSources, the `["fred"]` router ranks of `cmd/ot`, and the nyfed fill that
`obs.series_definition.secondary_source` chose).

## Where to look

- `ot sources show` prints where the order came from (the file path, or "default" when there is no file) and every
  entry: `price_bar/us_stock`, `price_bar/jp_stock`, `price_bar/index`, `price_bar` (every other class), `fx_rate`,
  `series_point`, `series_point/<series_id>`, then `rank <dataset>` (the write priority).
- The default is `internal/sourceorder/default.toml`, compiled into the binary; it equals the behaviour before the change.

## How to change it

- Write `$OT_HOME/sources.toml`, or the path in `$OT_SOURCES_FILE`; an entry the file leaves out keeps its default.
  Restart the service; no rebuild.
- A missing file is the default. An invalid file (bad TOML, unknown dataset or class, empty or repeated source, a
  fetched source missing from the dataset's `[rank]`) stops the start with the reason.
- A source that is not listed is not asked. The first source of `fx_rate` is the primary (upsert, the run result; the
  list must hold `ibkr_midpoint`); later ones only fill days with no row. For `series_point` a series whose entry
  lists `nyfed` after `fred` gets nyfed only for a run day FRED gave no value, written by fill.
- `bars_refresh` asks the sources of the key's class in order and stops at the first that answers without error.
  A job built without a yfinance source asks IB only.
- `obs.series_definition.secondary_source` is no longer read; the column stays, and `[series_point.series]` replaces it.

## The one exception

`ReplacePriceBars`, the whole-range yfinance pull after a split or dividend, stays as it is: the adjusted series must come from one source.
Not covered by the file: live quotes, IV history, option chains, `reconbars` cross-checks and the `macroevents` calendar, which are direct paths.

# fill progress (ops.fill_progress, view rd.fill_progress_r1)

Filling is incremental: one row per (dataset_id, subject_key) says up to which day the data is complete, and only
later days are looked at. Types and `Store` (`List`, `Put` by primary key) are declared in
`internal/store/fillprogressapi` and re-exported by `internal/store/fillprogress`; the implementation is
`internal/store/fillprogresspg`. Only ot_runner writes (INSERT, UPDATE); ot_ro_pages and ot_runner read the view.
`ot scheduler` uses it for obs.price_bar and obs.fx_rate (`cmd/ot/fill_pass.go`, R-optdesk-388). A request for a day
before the dataset contract's start whose key the run ledger marks present is forced, or the run would skip the key.

It also uses it for the macro series and the implied volatility (R-optdesk-389):

- obs.series_point: the daily, weekly and monthly series of `fredseries.Contracts()`. A day is expected only once the
  contract's maximum publish lag has passed. A request is for the last missing day of a run, or the next session when
  that day is none; `fred_series` fetches from its oldest gap. The series without a contract (the Wednesday ones, the
  daily DFEDTARU and DFEDTARL, the quarterly A191RL1Q225SBEA) have no row.
  The catch-up pass never asks `fred_series`. The daily run keeps refetching the last 14 and 460 days, which picks up
  revisions and is all that fills the series without a row: WALCL and WDTGAL are on the 14 days, so an older hole of
  these two needs a repair request by hand; the others are on the 460.
- readings.reading, keys `market.iv_ibkr|underlying|<name>`: the names each instance of `iv_history` plans, on the
  sessions of its market. The stored days are read in one query as `readings.iv_ibkr` of package presence, and the days stored `missing_input` `bad_input` as `presence.IvIbkrNoValue`: the source answered them.

- For obs.series_point a day stored with status no_value (read as `presence.SeriesNoValue`) is answered by the source:
  it counts like a day with a value, it is no gap.
- The expected frequency of a series is not relied on for new values: with at least 3 observation days in the last 400,
  the days after the newest one are asked only once the median interval between them has passed since it, then at most
  twice a day. The count of the day is kept in the process, so a restart resets it.

A request for these two is forced whenever the run ledger marks a wanted key present on its day.

## Columns

| column | meaning |
|---|---|
| start_day | first day with data; NULL until data has arrived. Earlier days are never requested |
| done_through | last expected day up to which nothing is left to fill |
| gap_from | first expected day after done_through without a value |
| empty_runs | the empty answers of the days after done_through, one record `{from, through, tries, day, at}` for each run of days answered alike: tries counts the UTC days on which the source answered them without a value, day is the latest of them, at the time of the latest answer |
| empty_tries, empty_day, empty_through | tries, day and last day of the record that holds gap_from. A row stored without empty_runs has only these, and they are read as the record from gap_from to empty_through, answered at last_try_at |
| skipped | days the source confirmed it does not have; never requested, never a hole |
| tried_through | last day a failed request asked for (or the day before new days that failed alone); next_try_at holds days up to it |
| new_tried_through, new_next_try_at, new_fail_count | the backoff of days after tried_through that failed on their own, apart from the gap |
| last_try_at, next_try_at, fail_count, last_error | the last attempt and the backoff |
| updated_at | the caller's time of the last change |

## Rules (`internal/store/fillprogress`, pure)

The caller passes the expected days (ascending, only up to the day that is due) and the days with a valid value.

1. `Plan` requests each run of consecutive expected days without a value as one range, and moves done_through to the
   expected day before the first gap. A subject without data is requested in full. start_day is the first day with a
   value once the days before it are settled: the data was stored before any request; or one answer covered both
   gap_from and that day (`Answered`); or every expected day before it is skipped. A failed request settles nothing,
   so a later day that arrives first does not become the start.
2. After a successful request the caller calls `Answered`; after a failed one `Failed`, both with the ranges asked,
   then stores the row; `Answered` also takes the days that have a value once the answer is stored. Every day asked
   that still has no value counts the UTC day of the answer once, in every gap the answer covers, not only the first.
   `Plan` passes (adds to skipped) every day without a value that was answered empty on at least 2 UTC days and has a
   later day with a value, in all gaps at once. Days that joined a gap later count on their own. Without a later
   value it never passes.
   A day answered empty is not asked again at once. With a later value it waits for the next UTC day. Without one
   (it may only not be published yet) it waits until 4 hours have passed since the latest answer. Days that have no
   answer yet are requested as usual. These waits do not change the backoff of failures (rule 3).
3. After failure 1, 2, 3 the wait is 1 hour, 4 hours, 1 day, then 7 days each time. It holds only days up to
   tried_through, so a day that becomes due is requested as usual. After a failure, days after tried_through are new:
   `Plan` never joins them into a range with the days up to it, and their failure counts in new_fail_count, not in the
   gap's fail_count, so the first one waits 1 hour. This holds also when the gap is due again and fails together with
   them. New days that failed share one count and time among themselves. Only a first failure has nothing to inherit:
   all days of that call share it. Call `Failed` with all ranges of the request that failed, or once per failed range;
   after an earlier failure both give the same row (on a first failure, ranges passed separately count apart). A day
   still held is not requested and ends the range before it. When a request for the gap fails while new days are held,
   the gap's wait stops before them, and the days asked for after them wait with them, at least 1 hour. An answer
   covering gap_from, or no gap left, ends both backoffs; an answer for other days ends the new days'.
   fail_count, next_try_at and empty_tries belong to one gap, identified by gap_from. When `Plan` finds another
   gap_from (also after a partial fill) it clears them, so the first failure of the new gap waits 1 hour. A new gap
   that had failed on its own as new days keeps that count and time.
4. `Audit` takes expected days and values of [start_day, done_through]. At the first expected day that has no value
   and is not in skipped, done_through moves back to the expected day before it (NULL if none) and the empty count and
   backoff are cleared, with all of empty_runs. It needs the same start_day, done_through and skipped as stored.

5. A gap with empty_tries of at least 5 and no value from gap_from on is long empty (a halt or a delisting; `LongEmpty`):
   `Plan` requests it only when 7 UTC days have passed since last_try_at. A value from gap_from on ends this. The caller
   logs one WARN line when a gap becomes long empty.

The numbers 2, 4 (hours), 5 and 7 and the waits are trial values.

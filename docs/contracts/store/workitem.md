# work ledger (ops.work_item, view rd.work_item_r1)

One row per (dataset_id, subject_key, day) says what is left to do for that item: a finished item is not touched
again, an unfinished one is retried by its count, and a restart reads only this ledger. `ot scheduler` uses it for
`fred_series`, `iv_history`, `bars_refresh` (both for every market), `fx_refresh`, `compute_figures` (every market), the
account jobs `account_capture`, `position_marks` (every market), `statement_capture` and `option_ledger`, the publication
jobs `fundamentals`, `master_filings` and `macro_events`, and the latest-only jobs `earnings_refresh`,
`dividend_capture`, `calendar_refresh`, `calendar_hours_us`, `calendar_hours_jp` and `underlying_resolve` (every
market), and the option jobs `option_open` (every market, with its contract, plan and list jobs), `option_eod`,
`option_eod_jp`, `option_eod_index` and `quote_snapshot`.

Types and `Store` are declared in `internal/store/workitemapi` and re-exported by `internal/store/workitem`, which
holds the rules; the implementation is `internal/store/workitempg`. Only ot_runner writes (INSERT, UPDATE);
ot_ro_pages and ot_runner read the view.

## Columns

| column | meaning |
|---|---|
| dataset_id, subject_key, day | the key. day is the observation day, or the first day of the observation period (2026-09-01 for September of a monthly series) |
| state | pending, running, retry (open); done, confirmed_none, given_up (finished) |
| attempts | failures in a row |
| next_try_at | when an open item is due; always set on an open item, NULL once finished |
| deadline | the latest end of a running item; always set on a running item |
| last_try_at | the time of the last attempt without a value |
| source_reply | what the source said last, verbatim |
| first_none_at | the time of the first explicit answer "no data" |
| last_none_at | the time of the latest one; a failure or an outage leaves it |
| input_hash | the hash of the inputs a computed item was computed from; NULL for every other item |
| formula_version | the version of the formula of that computation; NULL with input_hash |

Indexes: `work_item_open_idx` on next_try_at, over the open rows only; `work_item_day_idx` on day.

## Store

- `Insert` adds the items that are not stored and leaves a stored one unchanged; it returns how many it added.
- `Update` replaces stored items, all or nothing; a key that is not stored is an error.
- `Due(now, limit)` gives open items with next_try_at not after now, the earliest first. A running item is due only
  once its deadline is before now.

`workitempg` also has `Unfinished(ctx, since)`, not part of `Store`: the open items, those given up and those confirmed
without data from `since` on. The data health page reads it with `ot_ro_pages`. A request of scope `retry` makes the
scheduler reopen (`Reask`) the given-up and confirmed-none items it names before it runs (`cmd/ot/work_retry.go`).

## Notice of the items given up (`cmd/ot/given_up.go`)

`ot scheduler` reads the items in the state given_up (`workitempg.OpenGivenUp`) at its start and every 10 minutes and
sends the ones not yet said as one message: at most five are listed and the rest counted, with the path `/data-health`.
No quiet hours. Each giving up is marked in `alerts.sent` after the send, under
`given_up:<dataset>:<subject>:<last_try_at>` and the day of the item, so a restart does not say it again and an item
asked again by hand is said again when it is given up again. Items in any other state are never said.

## The data health page (`internal/pages/data_health_page`)

It reads the unfinished items (`Unfinished`) and the keys of every item (`Recorded`, not part of `Store`).

- No item is never "done", judged object by object: a planned key with an item of another object is still missing (the
  statements' one key `flex` stands for the items of all accounts). For the option quotes, the contract, plan and list
  jobs and the account jobs, a planned key of a day of the page without an item is listed, as is a key of an option
  quote dataset that ran that day and has none (batch keys aside); for the other datasets of
  the ledger, whose stored values may have no item, only a key the coverage says is missing. A past-window session of an
  option quote dataset in use with no plan record and no item is listed too. A day whose keys are batches (from before
  the open pull was kept by stock) counts as recorded once it has an item.
- Such an object is `等待拉取` while its window lasts and red `没有拉过` once it has passed: `stop_after` of an open pull,
  the end of the slot of the quotes, the session close of a close pull, else the end of the day in the job's zone.
- A missing object with runs of that day is judged by them and never says `没有拉过`: a newest run that found nothing
  published yet (`empty_before_close`, `early`) lists it as `来源还没给`, not counted and not red (for the datasets
  whose every planned object has an item, only while the window lasts); else it says why (`来源报错` after an error).
- A given-up item says `收到了但不够：收到 a/b` when its reply holds `收到 a/b`, `没有拉过` when its reply says so or it
  was cut off without a try or an answer, else `来源报错`.
- An item that waits for its source to publish (`retry`, no failure, an answer "no data") is listed with `来源还没给`
  and its next time, and is not counted.

## Rules (`internal/store/workitem`, pure)

`Decide(item, facts)` returns the item to store, `Done` and `Run`. The facts are the time, whether the day has a
valid value, whether a later day of the same dataset and subject has one, the outcome of an attempt without a value,
and what the source said. An outcome applies to open items only, and its verdict never says Run.

1. A valid value makes the item done, whatever its state was. done and confirmed_none are Done and never run;
   given_up is not Done and never runs on its own.
   An item whose first and latest answers "no data" are 24 hours or more apart becomes confirmed_none as soon as a
   later day has a value, with or without a new attempt, also after a later failure or outage, or once given up.
2. pending and retry run once next_try_at has come. A running item whose deadline has passed is unfinished: pending,
   or retry if it has a failure or an answer "no data"; its count and next time stay.
3. A failure (`OutcomeFailed`): after the 1st, 2nd and 3rd in a row the wait is 1 hour, 4 hours, 1 day; the 4th
   gives the item up.
4. An explicit "no data" (`OutcomeNoData`) is no failure and sets attempts to 0. first_none_at keeps the first one and last_none_at
   the latest.
   - With a later value: an answer 24 hours or more after the first one makes the item confirmed_none; before that
     the next ask is 24 hours after the first answer.
   - Without a later value (it may only not be published yet): the next ask is in 4 hours, and in 7 days once 5 days
     have passed since the first answer.
5. A disconnected source, as the caller knows it (`OutcomeSourceDown`): attempts and next_try_at stay.
6. `Reask(item, now)`, asking once more by hand: confirmed_none or given_up becomes pending, due now, with attempts 0
   and no first_none_at or last_none_at. Other items are unchanged.

A computed item (`Facts.InputHash` set) is judged by its inputs first: the same hash and formula version as stored, or
a value that is there for them, make it done and record them, so the same inputs never run it again; other inputs
reopen a finished item, due now.

A running time-out is not counted as a failure, so a restart costs an item nothing.

7. A kind of item may have waits of its own (`Facts.Waits`), and a cutoff (`Facts.Cutoff`). An open item whose cutoff
   has come is given up, and `source_reply` says so with the last answer; a run within its own deadline is not cut off.
   A next time never lies beyond the cutoff. A value found later still makes the item done. The cutoff is not stored:
   it follows from the job and the day.

All the waits are trial values, written in one place (`internal/store/workitem/decide.go`).

## Use by `ot scheduler` (`cmd/ot/work_ledger.go`, `work_gate.go`, `work_pass.go`)

- Items: dataset `obs.series_point` (the series with a contract; a day is listed once its maximum publish lag has
  passed) and `readings.reading` (the implied volatility; the sessions of each market). A stored value needs no item:
  one is added only for an expected day without a value and without an answer.
- Daily bars (`obs.price_bar`, the sessions of each market) and the rate (`obs.fx_rate`, the sessions of any market)
  are expected from the start of their completeness contracts. A run of missing days of one subject is one request, at
  most 400 days for the bars and 14 for the rate.
- Decision, reduced coverage: a hole before that start gets no item and is not looked for, also when it lies after
  the first stored day. The removed fill pass looked from the first stored day.
- `obs.price_bar.history`: a subject of the bars without any stored day from that start gets one item, dated the start,
  and no item for a day until it has one; its run pulls the whole history. Such a subject expects no day before its
  first stored one (it was listed then). A split, dividend or restatement that makes
  `bars_refresh` pull a history again adds an item dated by the event; it is for runs of that day or later, and is done
  once such a run has ended without an error.
- `obs.fx_rate.refresh`, one item per run day: the daily run of `fx_refresh` runs once also when `fx_intraday` has
  stored a rate of the day. `fx_intraday` and the spot prices are not in the ledger.
- `fred_series.refresh`, one item per series and run day: the planned daily refresh runs once, also across restarts.
  A series without a contract has only this.
- Gate: every run of these jobs is judged (scheduled, check after a restart, catch-up, recovery). A run that no
  open item allows and that is no pending refresh does not reach the source and logs a WARN. A request the owner
  forced is not held back; the pass's own requests (forced for the subjects they name) carry the scope `work`, which is stored with the request, so one
  that waits over a restart is still judged. Each job stores its data before the items are written; an item left running whose value is
  stored becomes done at the next pass.
- Outcomes: a value is done; an answer without the day is "no data"; a broker error that says UNAVAILABLE is a
  disconnected source; any other error is a failure.
- Pass: at the start, at the earliest next time, after each close, at the latest every hour, and when the gateway's
  history is back. It names only the subjects with an item that may run. A series gap on a day without a session
  is asked for with the next session, forced when that day has its value already.

## The ledger alone decides (`cmd/ot/work_verdict.go`, `work_ready.go`, `runner.Ledgered`)

- The runner reads no mark, no gap of the store and no run history to judge a key of these jobs, sets no retry of its
  own and closes none. It asks the ledger: run, settled, waiting for an input, or later at a given time (rounded up to
  5 minutes).
- An input is there when its item is done or confirmed_none; one without an item when its data table has a value.
  The tables of other datasets (company facts) are read by the job, which says when it waits; for facts that will
  not come see below.
- A computed item that waits is pending with next_try_at 9999-01-01: no time and no attempt. An input item that
  becomes done or confirmed_none makes its waiters due.
  An item whose input settled, or that was reopened, between the judgement and the store stays due.
- The ledger asks for no company facts. A run of the fundamentals job stores an item for each issuer it asked for and
  its day, whether or not a figure waits: done when it brings facts, confirmed_none when it ends with no value, or
  without error and without a fact. Then it makes the waiters due. A failed, refused or cancelled run stores nothing.
  The answer is one for the whole run: an issuer without a fact beside others with facts reads done.
- A run under the ledger takes "confirmed to have no value" from the items (confirmed_none), never from the marks.
- Company facts that will not come count as confirmed none (`work_facts.go`), so the figure is computed with
  `input_state=absent`: the `fundamentals` job is wired and its plan does not name the company, or an item of its
  facts for the figure's day or a later one is done or confirmed_none and the figure still finds no fact filed by its
  day. A failed pull stores no item. Without the job (its configuration is missing) the figure waits.
  Facts that settled after the run of the figure started are not taken as absent: the figure stays due.
- The pass makes due the items that wait for such facts, once per process (an item counts once its write succeeded).
  Facts that arrive later change the inputs of a figure done as absent, but do not reopen it: they wake only figures
  that wait. A done figure is computed again only when its run is asked for; the comparison of inputs then computes it.
- A request of the pass refused with no_key or no_plan counts as a failure of every due item it was for.
- `ledger.swept` items (done; subject `job|subject`) mark that the ledger was brought up to a day. The first pass of a
  process reads no stored days of a marked subject without a due item.

## Computed items (`cmd/ot/work_compute.go`, `work_wake.go`)

- Items: dataset `readings.reading`, subject `name|subject_kind|subject`, day the as-of day; one for every figure
  `compute_figures` evaluates, in every market.
- Gate: the job asks the ledger before it computes a figure (`computefigures.WithInputLedger`, put on the context of
  every run, so scheduled runs, backfills, restarts, wakes and requests all pass it). The inputs it was computed from
  already are not computed again; a run that asks for them by key logs a WARN.
- First start: a figure without an item whose day has a reading with a value is taken over, done with the hash of its
  inputs now, without computing.
- Wake: after a run of a job of the ledger, the values of the subject of the last 30 days are compared with those
  before it (bars by their close, `presence.PriceBarCloses`). A new, changed or removed value sets the items that
  read it, directly or through another figure, back to pending, from its day to today. A missing item is added for
  each day of a changed value that is before today. Equal values wake nothing. The 30 days are a trial value.
- Pass: it asks `compute_figures` for the due items by day. Each queued request counts as an attempt, unless the
  item was written meanwhile: an item it does not compute waits 1 hour, 4 hours, 1 day and is then given up. An item no job plans any more is done.
- The cell catch-up asks `compute_figures` for no day while the ledger is on; the manual repair and forced runs stay.
  A forced run by hand computes a figure only when its inputs differ.

## The account jobs (`cmd/ot/work_days.go`)

One item for each session of the job's calendar and subject, due at the close plus the offset of the job. A day without
a session has none.

| job | dataset of the items | subjects | obtained when | after a failure | cutoff |
|---|---|---|---|---|---|
| `account_capture` | `account.capture` | `daily` | every gateway account has a capture of the day, of any source | 1 h, 1 h (three tries) | end of the day in New York |
| `position_marks`, `_jp` | `account.position_mark`, `.jp` | `daily` | every position of the market has a mark row and one has a price; a run without an error | 1 h, 1 h | end of the day in the market's zone |
| `statement_capture` | `account.capture` | each account | the account has a capture of the day | 1 h, 4 h, 1 d | none |
| `option_ledger` | `optionledger.flex_trade_row` | each account | the ok fetches reach the day; a run without an error | 1 h, 4 h, 1 d | none |

- A run without an error that stores nothing of the day ("not ready yet") counts as a failure, not as "no data".
- `ledger.started` (done, subject the job) holds in `source_reply` the first session the ledger keeps items of: the
  newest one due when the ledger first saw the job, or the day after it when that day was over with nothing stored.
  A day stored already gets a done item and is not asked for.
- After a run of one of these jobs the items of the others are judged again: a statement settles the snapshot item of
  its day, also one given up.
- The requests of one day are queued with `option_ledger` first (`statement_capture` reads the sections it stores) and
  `position_marks` last (it reads the captures). The runner gives a named ledger job the keys it
  plans also when another job of the day's plan holds them.
- The order of the queue does not serialize the runs, so a `statement_capture` item of a day also waits, using no try,
  while the `option_ledger` items of that day are running or due: the pass does not ask for it and the gate blocks a run
  of it. A run the owner forced waits only for a running one.
- The catch-up pass, the weekly scan and the gap syncer leave these datasets.

## The publication and latest-only jobs (`cmd/ot/work_publish.go`)

They share the gate and the pass of the account jobs. One item for each session of the job's calendar and each subject
the job plans for it, due at the slot of the job (its anchor and offset). A run without an error makes its items done,
also when nothing was published.

| job | dataset of the items | run together | source |
|---|---|---|---|
| `fundamentals` | `obs.fundamental_fact.pull` | one by one | SEC |
| `master_filings` | `masters.filing` | one by one | SEC |
| `macro_events` | `obs.macro_event` | one by one | FRED |
| `earnings_refresh`, `_jp` | `obs.earnings_date` | all issuers | Alpha Vantage, J-Quants |
| `dividend_capture`, `_jp` | `obs.dividend_expectation` | all issuers | gateway |
| `calendar_refresh` | `master.session_day` | all calendars | pyside calendar |
| `calendar_hours_us`, `_jp` | `master.session_hours_notice` | one by one | gateway |
| `underlying_resolve`, `_jp` | `settings.underlying` | one by one | gateway |

- Publication jobs (the first three): an explicit "no data" is an answer, confirmed by a second one 24 hours or more
  after the first (`confirmed_none`). A failure waits 1 hour, 4 hours, 1 day and then gives the item up. A later day's
  done item of the same subject ends the older open ones: a run fetches what is published now.
- Latest-only jobs (the others): items of today only, three tries an hour apart, given up when the day ends in the
  market's zone. No past day is asked.
- A source that cannot be reached (gateway UNAVAILABLE; no HTTP answer, 429, 502, 503 or 504) counts no try, and no
  item of it runs for an hour; then one run tries it again. The pause is not stored.
- The ledger keeps what a job planned for a day: an hour for today, until a restart for a past day. A verdict does not
  plan the job again.
- `underlying_resolve` takes `max_names` a run: the first plan at or after the slot is all of the day, kept in a done
  item `ledger.planned` (subject the job, `source_reply` one subject a line). Names settled make no room for more.
- A run that says which subjects it got nothing for (`earnings_refresh`, `dividend_capture`) counts a failure for those.
- `obs.fundamental_fact` items are not these: they say whether the facts are there for the figures (`work_facts.go`).
- First start: a subject whose run of the newest due session ended without an error is stored as done (`adopt`).
- A run the owner forced for a day the ledger keeps no item of runs as asked.
- The catch-up pass, the history recovery and the gap syncer leave these datasets. The data health page does not yet
  read their items: it lists these jobs from the coverage and the runs, as before.

## The history of the day sets (`cmd/ot/work_history.go`)

At the first read of a day set in a process (the start), the items missing on the sessions of its calendar from the
first day of the data health page up to today are recorded from what is stored, for the days the set has no other way
to: the days up to yesterday of a set of today only, the days before `ledger.started` of any other, and the first day
itself of a close pull or an open pull. That first day is the oldest of the newest 10 sessions of XNYS
(`data_health_page.FirstDay`, which the page uses too), for the jobs of every calendar: a calendar may have more or
fewer than 10 sessions from it on.
An item that is stored, whatever its state, is left. A day without a session and a subject that is not in the plan of
that day get none. Nothing is pulled and no message is sent.

- An open pull is judged per stock by the stored rows of its plan (`optionopen`, `stockShares`), a close pull by the
  stored rows of the day and its run records, whichever says more (`optioneod`, `StoredShare`). The subjects of a close
  pull are the keys stored as expected that day, else those the job plans for it. Another job is done when the stores
  hold what the item is for, or a run without an error ends such an item.
- At the share: done. Else given_up, and `source_reply` starts with `补记：` (`history_zh.tmpl`): `收到 a/b`,
  `没有拉过`, or the error of the last run. The notice of the items given up leaves these out.
- A day still in its window is left to the ordinary pass, unless its share is met or a run ended it for good.

## The option jobs (`cmd/ot/work_options.go`)

One item for each session of the job's calendar and subject, of today only: no past day is asked. A batch is only how
the contracts are pulled, never an item. A stock with no contract to ask has no item of the open pull.

| job | dataset of the items | subjects | obtained when | after a failure | cutoff |
|---|---|---|---|---|---|
| `option_open`, `_jp` | `obs.option_open`, `.jp` | each stock of the plan | 95% of its planned contracts have an answer; a contract without a quote is answered | 5 min | end of the pull window |
| `option_eod`, `_jp`, `_index` | `obs.option_eod`, `_jp`, `_index` | each stock | a run without an error | 15 min | the session close |
| `quote_snapshot` | `obs.quote_snapshot` | each slot | a run without an error | 3 min, 3 min (three tries) | end of the slot's window |
| contract, plan and list jobs of `option_open` | `master.option_contract*`, `plan.option_open_item*`, `master.option_list*` | the keys of the job | a run without an error, or with nothing to ask | 1 h, 1 h | end of the day |

- A pull asks a contract without an answer once more inside the same run. A stock still under 95% after it is given up
  at once; `source_reply` says how many contracts have no answer, and `收到 a/b` of those expected. It is not asked
  again.
- A close pull is run again only while a contract without an answer was sent less than twice (the budget of a run was
  spent, or the run failed before its share was judged). The run again asks no answered contract and no contract a third
  time; a new process takes that over from the stored rows of the day's capture (a failed call stores none). A close pull
  under its share is given up like a pull, with how many contracts have no answer.
- An item left running by another process is due at once: a restart inside the window pulls the open stocks only.
- A stock that has its share in the stored rows is done without a pull, so data stored before the ledger kept the job
  is not pulled again. The close pulls judge the first day by the same share (above); the other jobs take over a run of
  the day without an error (`adopt`).
- The catch-up pass, the history recovery, the gap syncer and the weekly scan leave these datasets.
- The data health page lists the open and given-up items by stock, and what the plan has without an item (below).

## Jobs run by their schedule alone (`cmd/ot/work_scheduled.go`)

`spot_refresh_us`, `spot_refresh_jp` and `fx_intraday` have no item. A key runs once, between its slot and the next one.
A failed slot is not tried again and not filled later, and no gap is opened for these datasets.
Which slots ran is kept in the process only, as nothing is stored for these jobs: a process that restarts inside a slot
runs that slot once more, also when it had failed (at most 30 minutes for `fx_intraday`, one for `spot_refresh`).

## The derived jobs (`cmd/ot/work_derived.go`, `work_due.go`)

`option_candidates`, `book_risk`, `data_check` and `recon_bars` (each market) keep one item per object and day in the
dataset `derived.<job id>`, due at the slot of the job. A run computes, in one run of the job, the named objects and
every other object of the day whose item is due; a done item is not computed again. An input that settles (an input
the job declares, else any item of the day of the jobs it follows) sets the done items that read it back to pending
and frees the waiting ones. An input that is given up frees the waiting ones too. An input that settles during the run
of an item leaves that item due again. `option_candidates` run for some stocks writes the other stocks' rows of the newest run
again, under the new run, since readers take the newest run of a day.

The ticker asks the ledger through optional methods of its reconciler: `RunDue` requests the due items alone, `Audit` is the daily pass.

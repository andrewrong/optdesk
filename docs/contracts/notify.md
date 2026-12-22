# notify contract

## Responsibility

Says missed work once, as one plain-text message. The scheduler process calls `Notifier.NotifyGaps(ctx)` after each gap pass; notify reads the open gaps that have no `reported_at`, sends one text and marks the gaps it printed. notify is the one owner of `ops.job_gap.reported_at`; the pages never write it. It never decides that something is missed and never runs a job. Design: `docs/design/notify.md`.

## Inputs

- `notify.GapSource`: `OpenGaps(ctx)` (from `store.SchedulerLedger.Status`) and `MarkGapReported(ctx, g, at)` (from `store.SchedulerLedger.MarkGapReported`), joined by an adapter in `cmd/ot`. Gaps are `store.Gap`.
- `notify.Sender`: `Send(ctx, text)`; nil only when the service confirmed the delivery.
- `clockwork.Clock` and `notify.Config{QuietFrom, QuietTo, Zone}` (defaults `DefaultQuietFrom` 23:00 and `DefaultQuietTo` 07:00; the window may cross midnight).
- Secrets: `OT_TELEGRAM_TOKEN` and `OT_TELEGRAM_CHAT_ID` (`notify.TokenEnv`, `notify.ChatIDEnv`), two lines of `$OT_HOME/.env` read by the wiring only. They are in no code, fixture, log line or error text.

## Outputs

- `NotifyGaps` returns the number of gaps reported; each gap printed is marked with `MarkGapReported`, the only write notify can make. One pass makes one send attempt; there is no `Run`, loop or sleep.
- Constructors: `notify.NewNotifierFunc` (`internal/notify/core`), `notify.NewTelegramSenderFunc` (`internal/notify/telegram`), `notify.NewDryRunSenderFunc` (`internal/notify/dryrun`); fakes in `internal/notify/notifytest`.

## Invariants

- Delivery is at-least-once: the mark comes after a confirmed send, and only for the gaps printed in the text. A failed send marks nothing; a failed `MarkGapReported` after a confirmed send returns the error and is retried at the next pass, so a text may repeat only in that case.
- Gaps with `ClearedAt` or `ReportedAt` set are not said. Inside quiet hours nothing is sent and the rows stay unmarked.
- The text is built from the job or dataset id, the day and a fixed reason word; it carries no account id, path, token, chat id or error text.
- `ErrSend` is the error class of a failed delivery; its text never holds a token, a chat id or a URL.
- `internal/notify` holds `api.go`, `api_test.go` and `fact.go` (the body of `FactOf`); it depends on `store`, `clockwork` and the standard library.

## Market alerts

- `AlertNotifier.NotifyAlerts(ctx)` is a second pass beside `NotifyGaps`, built by `notify.NewAlertNotifierFunc(AlertDeps, Sender, clock, Config)` (`internal/notify/core.NewAlerts`). `AlertDeps{Rules, Evaluate, Read, Sent}` names `compute.EvaluateAlertsFunc`, `compute.ReadingFunc` and `store.SentStore`. `Notifier`, `Sender` and `Config` are unchanged.
- The quiet window is the one of `Config` (`QuietFrom`, `QuietTo`, `Zone`); there is no second setting. Inside it the pass returns 0 and reads nothing; a fired alert without a mark is said by the first pass after the window.
- Alert text (risk-alerts Decision 9): first line `optdesk: N market alert(s)`, then one line per alert sorted by level (`d`, `w`, `n`), day, rule id: `<D|W|N> <Title>: <Detail> (data of <DataDay>) <Day>`; at most 20 lines, then `and M more`; under 3500 bytes; plain text, one message per pass. No account id, DSN, path, token, chat id or error text.
- Public-subject rule: only results that are `fired` and `Public` (the rule's subject is in `public_subjects` of the rules) are sent; a non-public result is never sent.
- Mark-after-send rule: `SentStore.MarkSent(ctx, ruleID, day)` is called only after `Sender.Send` returned nil, and only for the alerts printed, never for one behind "and M more". A failed send marks nothing; a failed mark is retried at the next pass, the one case where an alert can repeat. Results with a mark in `alerts.sent` are not sent again.

## Morning report

- `MorningNotifier.NotifyMorning(ctx) (bool, error)` is a third pass beside `NotifyGaps` and `NotifyAlerts`, built by `notify.NewMorningNotifierFunc(MorningDeps, Sender, clock, Config)` (`internal/notify/core.NewMorning`). `MorningDeps{History, Expect, Sent}` names `gaphistory.Reader`, `store.GapReader` and `store.SentStore`. The return value is true when a message was sent.
- `Config` gains `MorningFrom` and `MorningUntil` ("HH:MM" in `Zone`; empty means `DefaultMorningFrom` 08:00 and `DefaultMorningUntil` 12:00). Outside that window the pass returns false and reads nothing.
- One message per calendar day, sent even when nothing happened; the day is marked in `alerts.sent` under `MorningRuleID` (`morning_report`) only after a confirmed send. Design: `docs/design/option-notices.md`.

## Slow-run notice

- `SlowNotifier.NotifySlowRuns(ctx) (int, error)` is a fourth pass beside `NotifyAlerts`, built by `notify.NewSlowNotifierFunc(SlowDeps, Sender, clock, Config)` (`internal/notify/core.NewSlow`). `SlowDeps{Runs, Mark, Figures}` names `jobrun.JobRunReader`, `SlowMarker` (the `MarkSlowNotified` of the ledger) and `jobrunapi.FiguresFunc`. Design: `docs/design/scheduler-per-job.md`, Decision 7.
- It reads `Running` and `Usuals`, asks the figures which runs without `slow_notified_at` are slow, and sends one text per such run. `MarkSlowNotified` is called only after the send was confirmed; a failed send marks nothing and the run is tried at the next pass. A marked run is never sent again, across restarts too. Inside the quiet window of `Config` it returns 0 and reads nothing.
- Each notice writes one log line `job_run_slow` (`job`, `elapsed_s`, `usual_s`, `keys_done`, `keys_total`, `source`; no key text) that the dispatcher patrol reads.
- It is a notice only: it holds no lock set and no cancel func, and the interface has no method that stops, cancels or refuses a run.

## Gateway health

- `GatewayNotifier.NotifyGateways(ctx, []GatewayFact) (int, error)` is a fifth pass, built by `notify.NewGatewayNotifierFunc(Sender, store.SentStore, clock)` (`internal/notify/core.NewGateways`). `GatewayFact{Gateway, Farm, Since, Down, Up}`; `notify.FactOf(alias, answered, state, farms []GatewayFarm)` maps a health reading to a fact: `Down` is true when answered and `state` is `farm_broken` (`Farm` and `Since` of the farm not up the longest), or when there is no answer or `state` is `soft_lost` or `down` and `farms` holds `FarmConn` (`conn`, added by the caller with the `since` of `ops.gateway_state`). `Up` is true when answered and `state` is `up`. Design: `docs/design/gateway-health.md`, Decision 13.
- One text per incident, marked `gateway_<alias>_<farm>_<since_unix>` in `alerts.sent` (day of `Since`, UTC) after a confirmed send; a second incident of the same farm (later `Since`) sends again. A `conn` fact is sent only once it is `ConnGrace` (10 minutes) old. When a gateway with a marked incident is `Up`, one recovery text is sent and the incident is marked `<key>_up`. All marks are read on every pass (from day `0001-01-01`), so an incident with an old or zero `Since` is neither repeated nor left without its recovery text. `FactOf` is a func variable of `api.go` implemented in `internal/notify/fact.go`; `StateFarmBroken` names the state word. Aliases hold no underscore.
- A failed send marks nothing; the next pass sends again. No quiet window; `ot scheduler` runs the pass every 2 minutes on its own loop, apart from the ticker, and logs one `gateway notify` line per gateway with its decision. The text names the gateway by alias: a lost connection asks to look at the gateway window, a broken history farm to restart IB Gateway, any other farm to log in again; no account id, no port.

## Version history

- v1: interface declared (stage 1).
- v2: alert notifier interface declared (additions only).
- v3: morning notifier interface declared (additions only).
- v4: slow-run notifier interface declared (additions only).
- v5: gateway notifier interface declared (additions only).
- v6: `FarmConn` and `ConnGrace` added; a lost connection is `Down`.

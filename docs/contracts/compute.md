# compute contract

## Responsibility

Pure figures. `internal/compute` turns typed series into `Figure`s through seven interfaces declared in `internal/compute/api.go`: `Indicators`, `Stats`, `Rolling`, `SeriesOps`, `Units`, `Rules` and `Figures`. It stores nothing, reads nothing and has no clock: every figure method takes the as-of day. The package holds declarations only; implementations live in sub-packages behind the constructor function types (`NewIndicatorsFunc`, `NewStatsFunc`, `NewRollingFunc`, `NewSeriesOpsFunc`, `NewUnitsFunc`, `NewRulesFunc`, `NewFiguresFunc`).

## Inputs

- `Series` of `Point{Day, Value}`, ascending, one point per day.
- `[]contracts.SeriesPoint` (vintages and `no_value` rows) for `SeriesOps.FromSeriesPoints`.
- `[]ExpiryQuotes` of IBKR model values and a rate `Point` for `Iv30`.
- The as-of day (`contracts.Day`) of every figure, and a register `id` whose numbers come from `Rules`.

## Outputs

- `Figure{ID, Version, Subject, Day, DataDay, Value, Status, Reason, Observations, StaleRate}`. `ID` and `Version` come from `Rules`; `Day` is the as-of day the caller passed; `DataDay` is the day of the newest input point.
- Series functions return `[]float64` of the input's length.
- Errors are `contracts.TypedError`: `Permanent` for a bad period, unequal lengths, an empty input, NaN, Inf or a negative scale.

## Invariants

- Missing is marked, never faked. `Status` is `ok` or `missing`; a missing figure has a `Reason` (`no_input`, `short_history`, `stale_input`, `zero_range`, `bad_input`) and `Value` 0. No method returns NaN or Inf, a default, a previous value or a recomputed one. IV and Greeks come only from IBKR model values; a missing one is never recomputed.
- Day semantics. A figure whose newest input is older than the rule's `MaxAgeDays` against the as-of day is missing with `stale_input`. `StaleRate` of `Iv30` is true when `rate.Day != asOf`.
- Reading a stored series. `FromSeriesPoints` keeps, per observation date, the point of the latest realtime_start whose status is `present` and whose value is not null; a duplicate day cannot reach a figure.
- Warm-up. A series function returns a slice of the input's length with NaN before the first defined value; `Figures` turns an undefined entry into `missing`, with `short_history` when the history is too short, never a NaN value.
- Parameters are fixed per figure id by `Rules`, not per call; `Compare` (`Below`, `AtOrBelow`) is fixed per id.
- Standard library plus `contracts` only in this package; no I/O.
- A new field of `Rule` or a new `Figures` method is an interface change.
- `Figures.Combine(id, parts, asOf)` joins the figures of one subject and day by the convention of the rule: `vol_blend_v1` is the mean of three parts, `vol_diff_v1` is `parts[0]` minus `parts[1]`. Its `Day` is the as-of day, its `DataDay` the newest `DataDay` of the parts and `Observations` the count of parts; a wrong count or an unknown id is `bad_input`, a part that is not ok is `no_input`, and the newest part older than `max_age_days` is `stale_input`. Design: `docs/design/vol-edge.md#interface`.

## Alert rules

`AlertRule`, `AlertRules`, `AlertResult`, `ReadingFunc`, `EvaluateAlertsFunc`, `LoadAlertRulesFunc` and `DefaultAlertRulesFunc` are plain types and function types in `internal/compute/api.go`; the implementation (`internal/compute/alertrules`, a stub until its issue lands) is passed in by `cmd/ot`, so notify and pages hold it as a value. Design: `docs/design/risk-alerts.md#Interface`.

- States. `AlertResult.State` is `fired`, `clear` or `no_data`.
- Reasons. `Reason` is empty, or `no_reading`, `missing_input`, `unit_mismatch`, `stale_data` or `no_data_day`; a reason goes with state `no_data` only.
- Window. For each rule `read` is called for the days `today - 5` to `today` and the newest row returned is used; evaluation does not choose a winner, the `ReadingFunc` passed in applies the winner rule of the report page.
- Data-day rule. The row day is not the day of the data. The parameter `data_day` of the row is the day of its newest input: absent or not a day gives `no_data_day`; row day minus `data_day` above the rule's `MaxDataAgeDays` calendar days gives `stale_data`.
- Stale and missing data. `stale_data` and `no_data_day` are counted and logged by rule id, since they mean the data or the rule file is wrong.
- Comparison. Exact on decimal text (no float); `Detail` is built from fixed words and the stored value, never from free text of the rule file. `Public` is true when the subject is in `PublicSubjects`.
- Errors. A reader error is an error of the call, never `no_data`. A loader error names the key and the rule id and never a value.

## Ease

`EaseSeries`, `EaseBand`, `EasePart`, `EaseFigure`, `Ease` and `NewEaseFunc` are in `internal/compute/api.go`; the implementation (`internal/compute/ease`, a stub until its issue lands) is passed in by `cmd/ot`. Design: `docs/design/ease-v2.md#Interface`.

- Arithmetic. `Ease` of `macro.ease` is exact (no float drift in the sums); the value and each part's score are rounded half-even to 2 places.
- Parts. `EaseFigure.Parts` always has four entries, in the order `net_liquidity`, `us10y`, `fed_funds`, `hy_oas`; a part without a figure is missing with a reason and an empty `DataDay`.
- Band. `Band` is `tighter`, `steady` or `looser`, and empty when the figure is missing.
- Unknown id. A missing figure with reason `bad_input`, as `Figures`. Pure: no I/O, no clock.

## Option candidates

`CandidateKind`, `GateStatus`, `GateResult`, `OptionQuote`, `EarningsInfo`, `DividendInfo`, `AliasFunds`, `CandidateInput`, `Candidate`, `CandidateParams`, `OptionCandidates` and `NewOptionCandidatesFunc` are in `internal/compute/api.go`; the implementation (`internal/compute/optioncand`, a stub until its issue lands) is passed in by `cmd/ot`. Design: `docs/design/option-candidates.md#Interface`.

- Arithmetic. Exact (`math/big.Rat` in the implementation), no float. Money, rates, prices and the `DGS3MO` rate are decimal text.
- Float to decimal. The caller converts each stored float with `strconv.FormatFloat(v, 'f', -1, 64)` and rounds half-even to 4 places before it reaches `CandidateInput`, so 1.99 is 199/100 and 0.1 is 1/10.
- Rate. `DGS3MO` is percent: the text "4.20" is the ratio 0.042 (`value / 100`).
- Days. `CandidateInput` carries the run day, the chain day and the XNYS session days as ascending day texts (oldest input date to the run day), so every age in sessions is a difference of positions and the rule needs no calendar and no clock. The chain is fresh when its day is the latest session day on or before the run day or the session just before it (a Monday run reads Friday's chain, a holiday is skipped because only session days are listed); a chain day two or more sessions old, after the run day or not in the list gives `unknown` `stale_chain`.
- Status. Each gate is `pass`, `block` or `unknown`; unknown is not a pass. The row is `blocked` if any gate blocked, else `unknown` if any is unknown, else `ok`. Gate results come in the fixed order of the rule of the kind (see the doc comment of `GateResult`).
- Rank. Only `ok` rows are ranked: annualized yield descending, then DTE, strike and instrument id ascending. A blocked or unknown row has rank 0.
- Formulas. Annualized yield is `(bid / strike) x (365 / DTE)` for a put and `(bid / spot) x (365 / DTE)` for a call, stored to 6 places. Break-even is `strike - bid` for a put and `strike + bid` for a call. Pure: no I/O, no clock.

## Option ledger

`LedgerTrade`, `LedgerMark`, `LedgerInput`, `LedgerParams`, `LedgerPosition`, `LedgerCycle`, `LedgerResult`, `OptionLedger` and `NewOptionLedgerFunc` are in `internal/compute/api.go`; the implementation (`internal/compute/optionledger`, a stub until its issue lands) is passed in by `cmd/ot`. Design: `docs/design/option-ledger.md#Interface`.

- Kind of a row (Decision 6). An option (`assetCategory` OPT) with `openCloseIndicator` `O` is `open`; `C` with notes holding `Ep` is `expire`, `A` is `assign`, `Ex` is `exercise`, otherwise `close`; stock (STK) is `stock_buy` or `stock_sell` by the sign of `quantity`. A cancel or correction row is not entered in a figure: it is listed in `Review`, never a guess.
- Matching (Decision 8). Per alias and contract (`conid`, else `symbol:expiry:strike:put_call`) a closing event matches opens first in, first out. A close with no open before it is listed in `Unresolved`, never a negative lot and never in a figure. Long and short are one mechanism (the sign of the quantity). A lot closed in two steps is two positions. Spreads are not grouped. An assignment before the expiry date is `early`. An `assign` or `exercise` closes only the option position; shares come only from the stock row of the delivery.
- Premium income (Decision 9). Per position, in the currency of the contract, before tax: `premium_income` is the cash of the opens plus the cash of the closes (`proceeds`), `commissions` the sum of `ibCommission` of its rows, `realized_pnl = premium_income - commissions` once the position is closed, expired or assigned; the premium is never moved into a share basis. For an open short, `unrealized_pnl = premium_income - commissions - mark x quantity x multiplier` (the mirror for a long), `mark` the mid of bid and ask of the newest mark. No mark, or one older than `MarkMaxAgeSessions` session days, gives an empty `unrealized_pnl` and `no_mark`; nothing is estimated.
- Wheel cycle (Decision 10). A cycle starts when shares appear (a `stock_buy`, an assignment shows as one) and ends when flat; shares are first in, first out. `cost_basis_per_share` is the buy price, the strike for an assignment; stock commissions are apart in `stock_commissions`; no premium is subtracted from a basis. `stock_realized_pnl = proceeds of the sale - basis of the shares sold - commissions of the sale`; `unrealized_stock_pnl = (stock_mark - cost_basis_per_share) x shares`. The cycle shows `stock_realized_pnl`, `premium_income` and the commissions as separate numbers; no total hides them.
- Numbers (Decision 11). Exact (`math/big.Rat` in the implementation), decimal text at every boundary, rounded half-even to 4 places in printed figures. No float. Every figure carries its currency; no function adds two currencies and there is no FX conversion.
- Input. One alias per call; `Trades` holds the latest revision of each transaction; `SessionDays` are ascending XNYS day texts supplied by the caller, so the rule needs no calendar and no clock. Pure: no I/O, no clock.

## Option structures and results

`LedgerFill`, `StructureQuote`, `HeldOption`, `StructureInput`, `StructureParams`, `Structure`, `StructureLeg`, `StructureFigures`, `FigureValue`, `PayoffPoint`, `GreekSet`, `StructureLevel`, `StructureResult`, `CaptureDiff`, `OptionStructures`, `NewOptionStructuresFunc`, `ResultInput`, `ResultSummary`, `ResultSection`, `ResultMonth`, `ResultEnding`, `ResultReliability`, `OptionResults` and `NewOptionResultsFunc` are in `internal/compute/api.go`, and `LedgerPosition` gains `Right`, `Expiry`, `Strike`, `OpenedOn`, `ClosedOn`, `OpenPrice`, `Fills` and `BrokerRealized`. Design: `docs/design/option-positions.md#Interface`.

- `FigureValue` is a `Value` or a `Gap` (`missing_quote`, `stale_input`, `unsupported_currency`, `no_rule`, `no_data`, `missing_input`); exactly one is set.
- Money and shares are decimal text rounded half-even to 4 places; `KeptShare` is a ratio of 6 places or empty. Pure: no I/O, no clock.

## Option notices

`NoticePosition`, `NoticeGuard`, `NoticeEarnings`, `NoticeValue`, `NoticeInput`, `NoticeParams`, `Notice`, `NoticeFact`, `CashDay`, `NoticeResult`, `OptionNotices`, `NewOptionNoticesFunc` and `DefaultNoticeParamsFunc` are in `internal/compute/api.go`. Design: `docs/design/option-notices.md#Interface`.

- Plain values and decimal text only; no float. Severities are `info`, `warn`, `act`. Pure: no I/O, no clock.

## Option tracking

`TrackQuote`, `TrackEvent`, `TrackHeld`, `TrackInput`, `TrackParams`, `TrackedOption`, `TrackRecon`, `TrackResult`, `OptionTracker` and `NewOptionTrackerFunc` are in `internal/compute/trackapi/api.go` (a declarations-only package, `api.go` and its test); `compute.LedgerPosition` is the one position type and gains nothing. Design: `docs/design/option-tracking.md#Interface`.

- Plain values and decimal text only; no float. An empty string is "no value". Order: `Open` by expiry, underlying, strike, position id; `Recent` by closing day descending, then position id; `Recon` by underlying, expiry, strike. Pure: no I/O, no clock.

## Rule parameters and settings form

`RuleParamSpec`, `RuleParams`, `NewRuleParamsFunc`, `FormToken`, `FormRequest`, `FormField`, `FormState`, `FormChange`, `SettingsForm`, `UploadChecker` and `NewSettingsFormFunc` are declared in the package `internal/compute/settingsapi` (declarations only, imports `time` only), not in `internal/compute/api.go`. `RuleParams` is the registry of the twelve owner parameters; `SettingsForm` issues the form token, guards a POST and parses a posted form; `UploadChecker` (`CheckUpload(r, maxBody, now)`) is a separate interface, reached by a type assertion on the form, that guards a `multipart/form-data` POST under the cap the caller names (design: `docs/design/flex-xml-import.md#2 upload-guard`). Design: `docs/design/settings-form.md#Interface`.

- Text only; no float. Pure: the clock is passed in.

## Valuation

`StandardOfFunc`, `BuildFilingsFunc`, `BandFunc`, `ImpliedGrowthFunc`, `ReturnAtPriceFunc`, `QuestionsFunc` and `DiagnosisFunc`, with `Standard` (`US_GAAP`, `J_GAAP`, `IFRS`), `Filings`, `FilingYear`, `FilingsResult`, `BandFigure`, `ImpliedRate`, `ImpliedResult`, `Analyst`, `ReturnLine`, `ReturnResult`, `Question`, `QuestionsResult`, `DiagnosisFigure` and `DiagnosisResult`, are declared in the package `internal/compute/valuationapi` (declarations only, imports `contracts` only), not in `internal/compute/api.go`. `ParamsFor` and `Params` belong to the implementation package `internal/compute/valuation`. Design: `docs/design/valuation.md#valuation-compute-interface`.

- `StandardOfFunc` gives the empty `Standard` when no standard is found, and `BuildFilings` then refuses with `no_standard`. `FilingsResult` carries the SIC text, its state and the refusal reasons of Decision 5.
- `ReturnResult` has four line keys per cost: `SPENDING_STAYS`, `SPENDING_EARNS`, `ANALYST_PATH` and `SPENDING_EARNS_ANALYST`. No verdict word is used.
- Text decimals only; no float, no library type. A figure that cannot be formed has a state and a reason, never zero. Pure: no I/O, no clock.

## Page figures

`PageFigures`, `NewPageFiguresFunc`, `HouseholdInput`, `HouseholdResult`, `AccountMoveIn`, `AccountMoveOut` and their line types are declared in `internal/compute/blockapi/api.go` (declarations only; the implementation is `internal/compute/pagefig`). Design: `docs/design/builders-wave.md#Interface`.

- Every figure is a `compute.FigureValue`; `blockapi` declares no figure type of its own. Pure: no I/O, no clock.

`TechParams`, `TechIn`, `TechResult` and `TechFunc` (the tech state of NDX against SPX) are declared in `internal/compute/blockapi/api.go`, additive to the interfaces above; the implementation is the pure function `techstate.Classify` in `internal/compute/techstate`, with `techstate.TrialParams` as the one source of the trial constants. Design: `docs/design/market-state-tech.md#Interface`. Tests: `TestTechContract` (`blockapi`) and `techstate_test.go` (`TestTechLaggingBothWindows`, `TestTechLaggingHardOnLongGap`, `TestTechLeadingMirror`, `TestTechInLineInsideBand`, `TestTechBandEdgeIsExact`, `TestTechOneRawDayDoesNotChangeState`, `TestTechTwoRawDaysChangeState`, `TestTechUsesCommonDaysOnly`, `TestTechRankOfEachState`, `TestTechFewerThan64CommonDaysIsShortHistory`, `TestTechStaleAfterMaxAge`, `TestTechBadCloseIsBadInput`, `TestTechNoClosesIsNoInput`, `TestTechRawDaysCountsTheFold`, `TestTechEvidenceTextsRoundHalfEven`).

- The state is decided on exact rationals from the 1-month and 3-month gap of NDX minus SPX; the texts are rounded half-even to 2 places for evidence only. The published state is a two-close fold over the raw states. Band, Hard and Fold are trial. Pure: no I/O, no clock, no float.

## Held figure

`HeldFigure` (method `HeldCompanies(HeldIn) HeldResult`), `NewHeldFigureFunc`, `HeldLineIn`, `HeldEarningsIn`, `HeldEarningsRow`, `HeldCompanyIn`, `HeldIn`, `HeldRow` and `HeldResult` are declared in `internal/compute/blockapi/api.go`, a figure of its own and not a method of `PageFigures`; the merge, share, sort and earnings rules are in the doc comment of `HeldCompanies`; the implementation is `pagefig.NewHeld`. Design: `docs/design/held-companies.md#Interface`. Tests: `TestHeldFigureContract` (`blockapi`) and `TestHeldMergesAccounts`, `TestHeldGapLine`, `TestHeldShare`, `TestHeldEarnings`, `TestHeldSortOrder` (`pagefig`).

## Family figure

`FamilyFigure` (method `Family(FamilyIn) FamilyResult`), `NewFamilyFigureFunc`, `FamilyIn`, `FamilyAccountIn`, `FamilyAccountOut` and `FamilyResult` are declared in `internal/compute/blockapi/api.go`, additive to `PageFigures`, which keeps its six methods; the counting, sum and gap rules are in the doc comment of `Family`. Design: `docs/design/household-family-total.md#Interface`. Test: `TestFamilyFigureContract` (`blockapi`).

## Family trend figure

`FamilyTrendFigure` (method `FamilyTrend(FamilyTrendIn) FamilyTrendResult`), `NewFamilyTrendFigureFunc`, `FamilyTrendAccountIn`, `FamilyTrendIn`, `FamilyTrendPoint`, `FamilyTrendAccountOut` and `FamilyTrendResult` are declared in `internal/compute/blockapi/api.go`, a figure of its own and not a method of `FamilyFigure` or `PageFigures`; the implementation is `pagefig.NewFamilyTrend`. The rule: a family day needs every account. A day on which one account has no point (missing, negative or malformed value, other currency, yen day without a rate) is not in `Family`, is never filled or zero, and counts in `LeftOut`; the family point is the sum of the account points of that day, USD, 2 places half-even; fewer than 2 family points give `Gap` `no_data`. Design: `docs/design/net-value-trend.md#Interface`. Tests: `TestFamilyTrendFigureContract` (`blockapi`) and `TestFamilyTrendSumsSameDay`, `TestFamilyTrendDropsDayWithMissingMember`, `TestFamilyTrendYenUsesDayRate`, `TestFamilyTrendBadValues`, `TestFamilyTrendGap` (`pagefig`).

## Holding figures

`HoldingFigures` (methods `Holdings(HoldingsIn) HoldingsResult`, `Risk(RiskIn) RiskResult` and `Movers(MoversIn) MoversResult`), `NewHoldingFiguresFunc` and their types are declared in `internal/compute/blockapi/api.go`, additive to `PageFigures`, which is unchanged. Design: `docs/design/pages-real-data.md#Interface`.

- `Holdings` gives value, unrealised profit and share of each position; an empty `Mark` is the gap `missing_quote`, never zero. `Risk` never reads `Mark`.
- Delta is in dollars per one dollar move of the underlying; vega is in dollars per volatility point.

## Option tile figures

`OptionTiles` (method `Tiles(OptionTilesIn) OptionTilesOut`), `OptionTilesIn`, `UsdText`, `OptionTilesOut` and `NewOptionTilesFunc` are declared in `internal/compute/blockapi/api.go`, additive to the interfaces above. Design: `docs/design/home-options-figures.md#Interface`.

- Each total is one exact sum rounded once: `Value` to cents half away from zero, `Dollars` to whole dollars half up. A figure that cannot be formed has a gap reason (`no_data`, `unsupported_currency`), never zero. Pure: no I/O, no clock.

## Global asset figures

`GlobalFigures` (method `Global(GlobalIn) GlobalResult`), `NewGlobalFiguresFunc`, `GlobalIn`, `SectorLine`, `RotationLine` and `GlobalResult` are declared in `internal/compute/blockapi/api.go`, additive to `PageFigures`, which keeps its six methods. The implementation is `pagefig.NewGlobal`. Design: `docs/design/report-global-assets.md#Interface`. Tests: `TestGlobalContract` (`blockapi`) and `global_test.go` (`TestProxyFormulaIsMarketMove`, `TestProxyOneDayBeforeDayGivesFigures`, `TestWeekendDayShowsFridayClose`, `TestProxyStaleAfterThreeWeekdays`, `TestProxyDifferentC0IsMissingInput`, `TestSectorExcessUsesUnroundedChanges`, `TestSectorNeedsSameDays`, `TestSectorStaleBenchmark`, `TestSectorC0DiffersFromSpy`, `TestNoSpyIsNoDataEverywhere`, `TestSectorTwentyNeeds21Closes`, `TestEmptySeriesIsNoData`, `TestNonPositiveCloseIsMissingInput`, `TestSectorsSortedByD5GapsLast`, `TestRotationFacts`, `TestRotationOmittedBelowSixRows`, `TestRotationOmittedWithoutD20`).

- The reference close c0 is the newest benchmark (SPY) close; every other series must have the same c0, and a sector row the same c5 and c20 days, else the gap `missing_input`. A benchmark c0 more than three weekdays behind `Day` is `stale_input` in every cell; no benchmark close is `no_data`.
- A sector cell is the change of the fund minus the change of the benchmark, each unrounded, the difference rounded half-even to 2 places (percentage points). Sectors are sorted by d5 descending, gap rows last, ties in input order; `Rotation` is nil with fewer than 6 rows that have a d5 or when no row has a d20. Pure: no I/O, no clock.

## Version history

- v1: the seven interfaces, the types and the constructor function types.
- v2: additions only: the alert rule types and function types above.
- v3: additions only: the ease types and `Ease` above.
- v4: additions only: the option candidate types and `OptionCandidates` above.
- v5: additions only: the ledger types and `OptionLedger` above.
- v6: additions only: the option structure and result types, `OptionStructures`, `OptionResults` and the eight `LedgerPosition` terms above.
- v7: additions only: the option notice types, `OptionNotices` and the two function types above.
- v8: additions only: the package `internal/compute/settingsapi` above.
- v9: additions only: the package `internal/compute/trackapi` above (option tracking types, `OptionTracker` and `NewOptionTrackerFunc`).
- v10: additions only: `PageFigures` and its types in `internal/compute/blockapi` above.
- v11: additions only: the package `internal/compute/valuationapi` above (valuation function types and result types).
- v12: additions only: `HoldingFigures` (later `Movers`), `NewHoldingFiguresFunc` and their types in `internal/compute/blockapi` above.
- v13: additions only: `OptionTiles`, `NewOptionTilesFunc` and their types in `internal/compute/blockapi` above.
- v14: additions only: the package `internal/compute/optionfigapi` above (`OptionFigures`, `NewOptionFiguresFunc` and their types).
- v15: additions only: the tech state types and `TechFunc` in `internal/compute/blockapi` and `internal/compute/techstate` above.
- v16: additions only: the package `internal/compute/masterchangeapi` below (`Func`, `Input`, `Params`, `Result`, `RulesVersion` and their types).
- v17: additions only: the package `internal/compute/masterroster` (`Roster`, `Parse`, `Manager`, `Link`): the embedded list of the 16 managers whose 13F filings `master_filings` keeps, checked on load (16 managers, distinct slugs, CIKs of 1 to 10 digits, chain periods that do not overlap). Pure data; `cmd/ot` is its caller.

## Option candidate figures

`PutFigureInput`, `PutFigures`, `OptionFigures` (method `Put(PutFigureInput) PutFigures`) and `NewOptionFiguresFunc` are declared in the package `internal/compute/optionfigapi` (declarations only, imports `contracts` only), not in `internal/compute/api.go`. Design: `docs/design/option-candidates-figures.md#Interface`.

- `PutFigures` carries the ITM probability and the excess yield; a figure that cannot be formed has a gap (`missing_input`, `stale_input`) and a sentence, its value fields empty, never zero. Pure: no I/O, no clock.

## Contract tests

- `internal/compute/blockapi/api_test.go` tests `PageFigures` and `HoldingFigures` (`Holdings`, `Risk`, `Movers`) from both sides: a fake and a caller that fills every input field and reads every output field.
- `internal/compute/api_test.go` tests the contract from both sides: a fake of each interface and a caller through the interface only; `TestAlertContract` does so for `EvaluateAlertsFunc` and `LoadAlertRulesFunc`.
- `internal/compute/settingsapi/api_test.go` tests `RuleParams` and `SettingsForm` from both sides: a fake of each and a caller that resolves a stored map and parses a posted form.
- The golden suites per interface (`internal/compute/contracttest`) come with later issues.
- `internal/compute/valuationapi/api_test.go` tests the seven function types from both sides: a fake of each and a caller that fills every input and reads every output field.
- `internal/compute/optionfigapi/api_test.go` tests `OptionFigures` from both sides: a fake and a caller that sets every input field and reads every output field.

## Liquidity figures

`Func`, `Input`, `Result` and their types are declared in the package `internal/compute/liquidityapi` (declarations only, not in `internal/compute/api.go`); `internal/compute/liquidity.Compute` is the one implementation. Design: `docs/design/liquidity-view.md#Interface`.

- Five derived figures: the change over 4 and 13 weeks (`Reserves4w`, `Reserves13w`), SOFR minus IORB in basis points (`SofrIorbBP`), the high-yield percentile (`HighYieldRank`), the reserves ratio (`ReservesOverAssets`) and net liquidity (`NetLiquidity`, taken from `Input.Net`, which `internal/compute/ease.NetLiquidity` implements). Levels carry their own data day and an age rule (4 days daily, 14 weekly).
- A figure that cannot be formed has an empty `Value` and a reason (`no_input`, `stale_input`, `short_history`, `bad_input` or `liquidityapi.MissingInput`), never 0. Pure: no I/O, no clock, exact decimal arithmetic, results are decimal text.
- Nothing is stored as a reading: the page calls `Func` when it builds.

## Market state figures

`Func`, `Input`, `Result` and their types are declared in the package `internal/compute/marketstateapi` (declarations only, not in `internal/compute/api.go`); `internal/compute/marketstate.Compute` is the one implementation and `marketstate.TrialParams` the one source of the trial constants (60, 21, 63, 200, 3, 4, 3, 800, 5 and 4). Design: `docs/design/market-state.md#Interface`. It computes the S&P 500 drawdown from its 60-session high (`Aux` is the high's day), the gap of each sector fund against SPY over 21 and 63 sessions by the rule of `report.sector_excess` (a fund has a figure only on SPY's newest day and SPY's day at the window's depth) with its position (`Of` counts the funds ranked, industry funds are never ranked), the rotation spots (today's and four tail spots, X the 63-session gap, Y the 21-session gap minus a third of the 63-session gap, from the unrounded gaps), and the daily history of the five market rows over the newest 3 calendar years (at most 800 points, `Total` before the cut; `sp500_vs_200d` and `vix_term` come from `Input.Figures`, a day missing in one input calendar has no point). A figure that cannot be formed has an empty `Value` and a reason, never 0; the reasons are `no_input`, `stale_input`, `short_history`, `bad_input` and `liquidityapi.MissingInput`, and the page maps them to the `Gap` reasons of `common.v2.json`: `no_input` to `no_data`; `missing_input`, `short_history`, `zero_range` and `bad_input` to `missing_input`; `stale_input` to `stale_input`; a nil reader or `Func` to `no_reader`. Pure: no I/O, no clock; gaps and the drawdown are exact decimal.

## Job run figures

`internal/compute/jobrun` implements `jobrunapi.SlowFunc` (`Slow`) and `jobrunapi.FiguresFunc` (`Figures`). Design: `docs/design/scheduler-per-job.md`, Decision 7.

- A run is slow when elapsed is more than the larger of 3 times usual and 10 minutes, with usual taken only from 5 or more samples; with fewer samples or none it is slow when elapsed is more than 60 minutes. Usual is not scaled by source or key count. `HasUsual` is false under 5 samples.
- The rule gives a notice only: nothing in compute stops, cancels or refuses a job. Pure: no I/O, no clock beyond the `now` argument.

## Family risk figure

`FamilyRiskFigure` (method `FamilyRisk(FamilyRiskIn) FamilyRiskResult`), `NewFamilyRiskFigureFunc`, `FamilyRiskAccountIn`, `FamilyRiskIn`, `FamilyRiskPut`, `FamilyRiskAccountOut`, `FamilyRiskCompany` and `FamilyRiskResult` are declared in `internal/compute/blockapi/api.go`, a figure of its own and not a method of `PageFigures`, `FamilyFigure` or `HeldFigure`; the implementation is `pagefig.NewFamilyRisk`. Design: `docs/design/household-risk.md#Interface`. Tests: `TestFamilyRiskFigureContract` (`blockapi`) and `TestFamilyRiskNeedAndCashAfter`, `TestFamilyRiskYen`, `TestFamilyRiskUnreadAccount`, `TestFamilyRiskCompanies`, `TestFamilyRiskEqualsHousehold`, `TestFamilyRiskCap` (`pagefig`).

- Pure: exact rationals (`math/big`), no I/O, no clock, no float. Amounts are USD text with 2 places, half-even.
- `Need` of an account is the sum of strike x multiplier x contracts of its `Obligations`; a JPY obligation is divided by `UsdJpy`; without a positive rate, or for another currency, the obligation and every sum it is part of is the gap `unsupported_currency`; an unreadable number is the gap `missing_input`. `CashAfter` is `Cash` minus `Need`; `Short` is true when it is below zero; `ShortCount` counts them.
- An account with `Read` false has the gap `missing_input` in `Need` and `CashAfter`, and `NeedTotal`, `CashTotal` and `AfterTotal` are that gap; no partial sum is returned. Its puts are not listed in `Puts`, and every company's `Put` and `Exposure` is then the gap `missing_input` (a sum that left an account out is never shown as complete).
- `Puts` has one row per underlying (USD cash of all accounts, aliases in input order without repeats, premium text, "" when unknown). `Companies` has one row per underlying of the stock lines and the puts: `Exposure` = `Stock` + `Put`, `Share` = `Exposure` over `Net` in percent; a stock line with a gap makes `Stock` and `Exposure` the gap `missing_quote`; a `Net` with a gap (or not above zero) makes `Share` a gap.
- `Puts` and `Companies` sort by amount descending, a row with a gap last, ties by underlying; at most 60 rows each, the rest counted in `Hidden` (the sum of both lists).

## Spread legs

`SpreadIn`, `SpreadFigures`, `SpreadResult`, `SpreadFigure` and `NewSpreadFunc` are in `internal/compute/spreadlegsapi/api.go` (a package of its own, as `internal/compute/api.go` is at its ratchet ceiling); the implementation is `internal/compute/spreadlegs` (`New()`). Design: `docs/design/spread-legs.md#1-legs-1-figure`.

- Net credit: the sum over the legs of `-Quantity x OpenPrice x Multiplier`, exact decimals, 2 places half-even; positive a credit, negative a debit. A leg with an empty or non-numeric open price gives the gap `missing_input`; a structure not in USD gives `unsupported_currency`; never "0".
- Break-evens: every price where the expiry payoff is zero, ascending, 4 places. Only for two or more legs of one expiry and not `other`, `collar` or `covered_call`; any other gives `BreakEvenGap` `no_rule`. A single crossing equals `Structure.Figures.BreakEven` of the matcher.
- `Expiry` is the shortest expiry of the legs; `DaysToExpiry` its calendar days from `AsOf` (0 or more). Rows come in `DaysToExpiry` ascending, then underlying, then id. Pure: no I/O, no clock.

## Master changes

`Func`, `Input`, `Params`, `Result` and their types are declared in the package `internal/compute/masterchangeapi` (declarations only, imports `contracts` only); `internal/compute/masterchange.Compute` is the one implementation and `masterchange.DefaultParams` the one source of the trial numbers. The rules are `masters_rules_v1`. Tests: `TestMasterChangeContractBothSides` (`masterchangeapi`) and `masterchange`.

Pure: no I/O, no clock, exact rationals (`math/big`), no float. Ratios (`Weight`, `T`, `A`, `M`) are decimal text of 6 places, half-even; values are whole US dollars.

- Input. One manager: quarters in ascending period order, each with its filings and `EntityChanged`, and the excluded CUSIPs. A period out of order, a form other than `13F-HR`, `13F-HR/A`, `13F-NT`, `13F-NT/A`, a `13F-HR/A` that is neither `RESTATEMENT` nor `NEW HOLDINGS`, a negative amount or value and a bad `Params` are a `Permanent` error.
- Effective holdings. Filings are applied by acceptance time (if any of a quarter has none: originals first, then by accession). An original or `RESTATEMENT` replaces the whole list, `NEW HOLDINGS` adds to it and marks a CUSIP held only there `LateDisclosed`. A notice has no holdings. Only rows with `AmountType` `SH`, no `PutCall`, more than 0 shares and a CUSIP not excluded count; rows of one CUSIP are summed. `Weight` is value over V, the total of the counted rows.
- Company. CUSIPs with the same first six characters are one company. A CUSIP whose issuer name (in either quarter compared) has the word `TR`, `TRUST`, `ETF`, `ETFS`, `FD`, `FDS`, `FUND` or `FUNDS` stands alone. This reads the name, as a 13F has no security type.
- `T`. A new company: its weight in this quarter. An exited one: minus its weight in the quarter before. Else the sum over its CUSIPs of share change x implied price (value over shares of this quarter, of the quarter before when the CUSIP is gone) over the larger of the two V.
- Protection rules. They work per CUSIP: the CUSIP they hit adds nothing to `T` and the company carries the reason, so `T` is 0 for a company of one CUSIP.
- State. `A` is the sum of |`T`|; `M` the median of `A` of the up to 8 comparable quarters before.

| Code | Kind | Rule (trial numbers in `Params`) |
| --- | --- | --- |
| `ok` | status | holdings and a comparison with the quarter before |
| `missing` | status | no original and no restatement: no filing, a `13F-NT` only, or a supplement only; no holdings |
| `not_comparable` | status | `EntityChanged`, the quarter before is missing or not in the input, or there is none; holdings but no changes, `A`, `M` or state, and nothing of it enters `M` |
| `new`, `exit` | action | held in this quarter only, in the one before only |
| `add`, `reduce`, `unchanged` | action | held in both: `T` above, below or equal to 0 |
| `split` | reason | the share factor, or its inverse, is within 1% of a whole number from 2 to 50, and share factor x price factor (value now over value before) is from 0.65 to 1.35 |
| `code_change` | reason | a CUSIP gone and a CUSIP new in one quarter with the same first six characters or the same name (upper case, no punctuation) and market values at most 20% of the old one apart; each pairs once, with the nearest value |
| `late_disclosed` | reason | a company new in this quarter whose rows all come from `NEW HOLDINGS`; action `new`, `T` 0 |
| `big_shift` | state | `A` >= 2 x `M` and `A` >= 0.10 |
| `adjusted` | state | not `big_shift`, `A` >= 0.03 |
| `steady` | state | the rest |
| `unavailable` | state | fewer than 4 comparable quarters before; `M` is empty |

`Changes` come by |`T`| descending, then `Key`; `Holdings` by CUSIP. Splitting one filer out of a combined filing, joining CIKs and the content of the exclusion list are the caller's work.

The unit of `ValueUSD` is also the caller's work (`masterbook.Build`), as some filers give a filing in thousands of dollars. Each filing is judged by the median of value over shares of its rows of shares (`AmountType` `SH`, no `PutCall`, more than 0 shares), over all its rows, before the rows of one manager are split out. Below 1 (in all filings held on 2026-12-25 thousands gave 0.0287 to 0.1710, dollars 3.66 or more) every row of the filing, `PRN` and options too, is multiplied by 1000. A filing with fewer than 3 rows of shares takes the unit of the filing of the same CIK and quarter with 3 or more (of several, the last accepted); without one it goes by its own median, and without any row of shares it is in dollars. `Quarter.ScaledAccessions` lists the filings turned into dollars, empty for none. Stored tables and the `rd` views keep the values as filed.

## Master books

`internal/compute/masterbook.Build` (pure) makes one `Book` per manager of its `Input` (the chain links have the fields of `masterroster.Link`; the caller converts the list), with one `Quarter` for every report period from 2023-12-31 to the last one before `Today`, the one still open for filing included. The CIK of a quarter is that of the chain link covering it; the quarter in which the CIK changes is `EntityChanged` for the change rules. A link with a `ManagerPrefix` keeps only the rows whose other managers have a name starting with it (any case; by name, not by number). `Status` is `filed` (with the `Result` of the `masterchangeapi.Func`), `notice_only` (only 13F-NT), `name_mismatch` (a cover without the link's `NameMatch`, or rows of which none is under the prefix), `not_yet` (no filing and the deadline, 45 days after the period moved past a weekend and the February holiday, not passed) or `missing`; only `filed` has a `Result`.

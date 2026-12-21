"""The adapter over ib_async: IbGateway implements Gateway.

The only file of src that imports ib_async. The connection is made on the
client after the guard is installed, with ib_async's async methods only; every
send waits for the message pacer first. The objects of ib_async are named `ib`
and `ib.client` and nothing else of ours is. This file returns statuses and
raises errors, and the transport turns them into records; its log records are
`quote_failed`, `dividend_failed` (one per target or key that fails with an unexpected
exception: type name and message only) and `quote_done` (one INFO line per contract).
Its market-data lines and their reqIds are kept by mktlines.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Awaitable, Callable, Sequence
from dataclasses import replace
from decimal import Decimal
from functools import partial
from typing import Any

from ib_async import IB, Contract, RequestError

from optdesk.ibkr import freshness, resolve_check, spec
from optdesk.ibkr import quote_recovery as qr
from optdesk.ibkr.accounts import drop_resubscribe, read_account, read_executions
from optdesk.ibkr.api import DividendKey, DividendReading, HistoryBar, HistoryRequest
from optdesk.ibkr.dividends import Release, TickError, TickText, read_dividend
from optdesk.ibkr.execlog import log_executions_read
from optdesk.ibkr.farm_probe import history_wait
from optdesk.ibkr.history import HistoryReader, WireRequest
from optdesk.ibkr.missing import _number, missing_fields, ticker_fields
from optdesk.ibkr.mktlines import Flights, ReqBook
from optdesk.ibkr.model import (
    AccountRows,
    ChainRow,
    ExecutionRows,
    QuoteRow,
    QuoteTarget,
    ResolveResult,
    SessionState,
)
from optdesk.ibkr.pacing import (
    DEFAULT_LINES,
    DEFAULT_SNAPSHOTS,
    Lanes,
    LineBudget,
    MessagePacer,
)
from optdesk.ibkr.quotelog import QuoteTimes, log_quote_done
from optdesk.ibkr.readonly_probe import prove_read_only
from optdesk.ibkr.timing import Clock, SystemClock, with_timeout
from optdesk.ibkr.transport import NotAllowed, OrderRefused

_log = logging.getLogger(__name__)
_DIVIDEND_LOG_MAX = 120  # characters of an exception text kept in dividend_failed
_QUOTE_LOG_MAX = 200  # the same for quote_failed


def _log_failed(event: str, exc: Exception, cut: int) -> None:
    _log.error("%s type=%s message=%s", event, type(exc).__name__, str(exc)[:cut])


def _decimal_text(strike: float) -> str:
    return format(Decimal(repr(strike)).normalize(), "f")


_CLIENT_ID_IN_USE = 326
_HELD = "held"  # a quote held by a 10197, never sent on as a status


class ClientIdInUse(ConnectionError):
    """Error 326 on connect: the client id is taken; retried with backoff."""

    def __init__(self, client_id: int) -> None:
        super().__init__(f"client id {client_id} is already in use (error 326)")


class _Job:
    """One quote in flight: woken by an update, an error or a disconnect."""

    def __init__(self, con_id: int) -> None:
        self.con_id = con_id
        self.event = asyncio.Event()
        self.grace = asyncio.Event()
        self.error: tuple[int, str] | None = None
        self.on_error: Callable[[int, str], None] | None = None
        self.blocked, self.lost = False, False  # 10197: line cancelled; session lost
        self.resubscribe: Callable[[], None] = lambda: None  # after a 1101

    def wake(self) -> None:
        self.event.set()
        self.grace.set()


_DIVIDEND = ("dividend",)


class IbGateway:
    """Gateway over ib_async; the constructor requires the guard installer."""

    def __init__(
        self,
        guard: Callable[[Any], None],
        *,
        host: str,
        port: int,
        client_id: int,
        market_data_type: int = 2,
        lines: int = DEFAULT_LINES,
        snapshots: int = DEFAULT_SNAPSHOTS,
        clock: Clock | None = None,
        ib_factory: Callable[[], Any] = IB,
        readonly_probe: Callable[[], Awaitable[None]] | None = None,
    ) -> None:
        self._install = guard
        self._host = host
        self._port = port
        self._client_id = client_id
        self._wanted_type = market_data_type
        self._clock: Clock = clock or SystemClock()
        self._make_ib = ib_factory
        self._probe: Callable[[], Awaitable[None]] = readonly_probe or (
            lambda: prove_read_only(
                host=host, port=port, make_ib=ib_factory, clock=self._clock
            )
        )
        self._id_in_use = False
        self._alias = ""  # the configured name, set by ProbedGateway
        self._pacer = MessagePacer(self._clock)
        self._lines = LineBudget(lines, self._clock)
        self._snapshots = LineBudget(snapshots)
        self._lanes = Lanes(self._clock)
        self._history = HistoryReader(self._clock)
        self._ib: Any = None
        self._connected = False
        self._generation = 0
        self._data_type = 0
        self._jobs: set[_Job] = set()
        self._flights = Flights()  # one subscription per conId at a time
        self._book = ReqBook()  # their reqIds, cancelled by reqId
        self._soft_lost, self._blocked, self._opening = 0, False, False
        self._losses = 0  # sessions lost so far
        self._recovery: asyncio.Future[bool] | None = None
        self._lost = asyncio.Event()
        self._account_lock = asyncio.Lock()
        self._probe_lock = asyncio.Lock()  # one probe of this gateway at a time

    # --- session ----------------------------------------------------------

    async def open_session(self) -> None:
        """Connect behind the guard and set the market-data type once."""
        previous = self._ib
        self._connected, self._soft_lost, self._blocked = False, 0, False
        self._lost = asyncio.Event()
        if self._recovery is not None:  # a probe of the old session ends with it
            self._recovery.cancel()
            self._recovery = None
        self._lines.reset()
        self._snapshots.reset()
        if previous is not None:
            previous.disconnect()
        ib = self._make_ib()
        self._book.reset(ib)
        self._install(ib.client)
        ib.client.apiEnd += lambda: self._on_end(ib)
        ib.errorEvent += self._on_error
        # the library's 1102 handler opens a summary it never cancels (limit 2)
        drop_resubscribe(ib)
        ib.RaiseRequestErrors = True
        self._ib, self._id_in_use, self._opening = ib, False, True
        try:
            try:
                await ib.client.connectAsync(self._host, self._port, self._client_id)
            except Exception:
                if self._id_in_use:
                    raise ClientIdInUse(self._client_id) from None
                raise
            if self._id_in_use:
                raise ClientIdInUse(self._client_id)
            try:
                async with self._probe_lock:
                    await self._probe()
            except BaseException:
                self._ib.disconnect()
                raise
            await self._pacer.start()
            ib.reqMarketDataType(self._wanted_type)
            self._data_type = self._wanted_type
            self._generation += 1
            self._connected = not self._lost.is_set()  # a 1100: 1102 revives
        finally:
            self._opening = False

    async def status(self) -> SessionState:
        return SessionState(
            self._connected,
            self._generation,
            self._data_type,
            soft_lost=bool(self._soft_lost) and not self._connected,
        )

    def _on_end(self, ib: Any, *, soft: int = 0) -> None:
        if self._ib is not ib:
            return
        self._connected, self._soft_lost = False, soft
        self._losses += 1
        self._lost.set()
        for job in self._jobs:
            job.lost = True
            job.wake()

    def _on_error(self, req_id: int, code: int, text: str, contract: Any) -> None:
        self._id_in_use |= code == _CLIENT_ID_IN_USE and not self._connected
        if code == 100:  # max message rate: log the load of the last second, back off
            _log.warning("error_100 starts=%d cancels=%d", *self._pacer.back_off())
        con_id = getattr(contract, "conId", 0) * (code != spec.CODE_COMPETING_SESSION)
        if not con_id and code in spec.SESSION_CODES:  # 10197 is per request: no gate
            self._session_code(code, text)
            return
        if spec.is_informational(code):
            return
        if spec.classify_error(code).shrink_budget:
            self._lines.shrink(code)
        for job in self._jobs:
            if con_id and job.con_id == con_id and job.error is None:
                job.error = (code, text)
                job.wake()
                if job.on_error is not None:
                    job.on_error(code, text)

    def _session_code(self, code: int, text: str) -> None:
        act = spec.transition(code, self._soft_lost)
        if act == spec.LOSS:
            self._on_end(self._ib, soft=spec.soft_cause(self._soft_lost, code))
        elif act == spec.END:
            self._on_end(self._ib)
        elif act in (spec.RESTORE, spec.RESTORE_NEW):
            if self._connected or self._soft_lost:  # a socket that ended stays down
                self._lost = asyncio.Event() if self._lost.is_set() else self._lost
                self._connected, self._soft_lost = not self._opening, 0  # open decides
                if act == spec.RESTORE_NEW and not self._opening:
                    self._generation += 1
                    for job in list(self._jobs):
                        job.resubscribe()
        elif act == spec.BLOCK:  # 10197
            self._blocked = True  # the quotes in hand stay, the lines are cancelled
            for job in list(self._jobs):
                job.blocked = True
                job.wake()
                if job.on_error is not None:
                    job.on_error(code, text)
        state = spec.state_word(self._connected, self._soft_lost)
        _log.info("session_code alias=%s code=%d state=%s", self._alias, code, state)

    async def _market_data_back(self, targets: Sequence[QuoteTarget]) -> bool:
        if not self._blocked:
            return True
        if self._recovery is None:  # one shared run; after a failed one, blocked stays
            self._recovery = asyncio.ensure_future(
                spec.probe_until_back(self._clock, partial(self._probe_data, targets))
            )
        recovery = self._recovery
        try:
            await asyncio.wait({recovery})  # a caller cancelled leaves it running
            back = not recovery.cancelled() and recovery.result()  # new session: no
        finally:
            if recovery.done() and self._recovery is recovery:
                self._recovery = None
        self._blocked = self._blocked and not back
        return back

    async def _probe_data(self, targets: Sequence[QuoteTarget]) -> bool:
        return await qr.probe_data(
            self._clock, self._flights, self._book, self._ib, targets
        )

    def _current(self, generation: int) -> bool:
        return self._connected and self._generation == generation

    def _session(self) -> tuple[Any, int]:
        if not self._connected:
            raise ConnectionError("the gateway session is not connected")
        return self._ib, self._generation

    async def _until_lost[T](self, work: Awaitable[T]) -> T:
        """Await work, or raise ConnectionError when the session is lost first."""
        task = asyncio.ensure_future(work)
        lost = asyncio.ensure_future(self._lost.wait())
        try:
            await asyncio.wait({task, lost}, return_when=asyncio.FIRST_COMPLETED)
            if task.done():
                return task.result()
            raise ConnectionError("the gateway session was lost")
        finally:
            for pending in (task, lost):
                if not pending.done():
                    pending.cancel()
            await asyncio.gather(task, lost, return_exceptions=True)

    # --- contracts --------------------------------------------------------

    async def _send_details[T](
        self, gen: int, request: Callable[[], Awaitable[T]], history: bool = False
    ) -> T:
        async def send() -> T:
            await self._pacer.start()
            if not self._current(gen):
                raise ConnectionError("the gateway session was lost")
            return await request()

        return await self._until_lost(self._lanes.pick(history).run(send))

    async def chains(
        self, *, sec_type: str, symbol: str, con_id: int
    ) -> Sequence[ChainRow]:
        ib, generation = self._session()
        try:
            found = await self._send_details(
                generation,
                lambda: ib.reqSecDefOptParamsAsync(symbol, "", sec_type, con_id),
            )
        except RequestError as exc:
            raise spec.BrokerError(exc.code, exc.message) from exc
        return [
            ChainRow(
                exchange=chain.exchange,
                trading_class=chain.tradingClass,
                multiplier=chain.multiplier,
                expirations=tuple(sorted(chain.expirations)),
                strikes=tuple(_decimal_text(s) for s in sorted(chain.strikes)),
            )
            for chain in found
        ]

    async def resolve(
        self,
        *,
        sec_type: str,
        symbol: str,
        exchange: str,
        currency: str,
        expiry: str,
        strike: str,
        right: str,
        multiplier: str,
        trading_class: str,
    ) -> ResolveResult:
        ib, generation = self._session()
        contract = Contract(
            secType=sec_type,
            symbol=symbol,
            exchange=exchange,
            currency=currency,
            lastTradeDateOrContractMonth=expiry,
            strike=float(strike) if strike else 0.0,
            right=right,
            multiplier=multiplier,
            tradingClass=trading_class,
        )
        try:
            details = await self._send_details(
                generation, lambda: ib.reqContractDetailsAsync(contract)
            )
        except RequestError as exc:
            if spec.classify_error(exc.code).not_listed:
                return ResolveResult(
                    False, 0, error_code=exc.code, error_text=exc.message
                )
            raise spec.BrokerError(exc.code, exc.message) from exc
        if not details:
            return ResolveResult(False, 0)
        if len(details) > 1:
            raise spec.AmbiguousResolve(f"{len(details)} results for one contract")
        return resolve_check.answer(
            details[0],
            expiry=expiry,
            strike=strike,
            right=right,
            multiplier=multiplier,
            trading_class=trading_class,
        )

    # --- account ----------------------------------------------------------

    async def account(self, *, summary: bool, positions: bool) -> AccountRows:
        """Read the summary and the positions of the one account; calls are serialized."""
        async with self._account_lock:
            ib, generation = self._session()
            return await self._until_lost(
                read_account(
                    ib,
                    self._pacer,
                    self._clock,
                    generation=generation,
                    summary=summary,
                    positions=positions,
                )
            )

    async def executions(self) -> ExecutionRows:
        """Read the executions of the day, complete rows only; calls are serialized."""
        async with self._account_lock:
            ib, generation = self._session()
            note = partial(log_executions_read, _log, self._alias)
            return await self._until_lost(
                read_executions(
                    ib, self._pacer, self._clock, generation=generation, on_counts=note
                )
            )

    # --- quotes -----------------------------------------------------------

    async def quotes(
        self,
        kind: str,
        targets: Sequence[QuoteTarget],
        on_quote: Callable[[QuoteRow], Awaitable[None]],
    ) -> None:
        row_spec = spec.kind_spec(kind)
        deadline = self._clock.monotonic() + spec.RECOVERY_DEADLINE_S
        self._lines.take_stats()  # the peak of this batch counts from here

        async def one(target: QuoteTarget) -> None:
            row = await qr.settle_item(
                clock=self._clock,
                deadline=deadline,
                try_once=partial(self._try_quote, row_spec, target, targets),
                connected=lambda: self._connected,
                losses=lambda: self._losses,
                release=partial(self._release_before_retry, target),
            )
            await on_quote(row)

        tasks = [asyncio.ensure_future(one(target)) for target in targets]
        try:
            await asyncio.gather(*tasks)
        finally:
            for task in tasks:
                task.cancel()
            await asyncio.gather(*tasks, return_exceptions=True)
            self._sweep_orphans()
            qr.log_batch_lines(kind, self._lines)

    async def _try_quote(
        self,
        row_spec: spec.KindSpec,
        target: QuoteTarget,
        targets: Sequence[QuoteTarget],
    ) -> QuoteRow:
        generation = self._generation  # one try on the session as it is now
        while True:
            try:
                row = await self._quote(row_spec, target, generation)
            except (ConnectionError, spec.BrokerError, OrderRefused, NotAllowed):
                raise  # the read-only guard's refusals are never an answer
            except Exception as exc:  # noqa: BLE001
                _log_failed("quote_failed", exc, _QUOTE_LOG_MAX)
                ts = self._clock.now().timestamp()
                return QuoteRow(
                    target.con_id,
                    spec.STATUS_ERROR,
                    self._data_type,
                    generation,
                    ts,
                    ts,
                    ts,
                )
            if row.status != _HELD:
                return row
            if not await self._market_data_back(targets):  # the deadline:
                return replace(row, status=spec.STATUS_DISCONNECTED)

    async def _release_before_retry(self, target: QuoteTarget) -> None:
        await asyncio.sleep(0)  # the pacer sends a cancel on the next turn
        self._sweep_orphans()
        qr.log_retry(target.con_id, self.mkt_lines_in_use(), self._lines)

    def _sweep_orphans(self) -> None:
        """Cancel market-data reqIds no request holds, and log the lines in use."""
        ib = self._ib
        if ib is None:
            return
        self._book.sweep(ib)
        _log.info("mkt_lines_in_use count=%d", self.mkt_lines_in_use())

    def mkt_lines_in_use(self) -> int:
        """How many market-data subscriptions of this session are open now."""
        return self._book.in_use()

    async def _quote(
        self, row_spec: spec.KindSpec, target: QuoteTarget, generation: int
    ) -> QuoteRow:
        async def once() -> QuoteRow:
            async with self._snapshots.lease():
                return await self._quote_once(row_spec, target, generation)

        return await self._flights.run(target.con_id, ("quote", row_spec), once)

    async def _quote_once(
        self, row_spec: spec.KindSpec, target: QuoteTarget, generation: int
    ) -> QuoteRow:
        con_id = target.con_id
        requested = self._clock.now().timestamp()

        def row(status: str, **rest: Any) -> QuoteRow:
            return QuoteRow(
                con_id,
                status,
                rest.pop("data_type", self._data_type),
                generation,
                requested,
                rest.pop("sent", requested),
                self._clock.now().timestamp(),
                **rest,
            )

        if not self._current(generation):
            return row(spec.STATUS_DISCONNECTED)
        ib = self._ib
        async with self._lines.lease():
            await self._pacer.start()
            if not self._current(generation):
                return row(spec.STATUS_DISCONNECTED)
            if self._blocked:
                return row(_HELD)
            job = _Job(con_id)
            self._jobs.add(job)
            contract = Contract(conId=con_id, exchange=target.exchange or "SMART")
            if target.currency:
                contract.currency = target.currency
            if target.trading_class:
                contract.tradingClass = target.trading_class
            if target.sec_type:
                contract.secType = target.sec_type
            sent = self._clock.now().timestamp()
            ticker: Any = None
            watch: Callable[..., None] | None = None
            grace_ended = False
            held: list[int] = []
            try:
                ticks = row_spec.generic_ticks
                ticker = self._book.subscribe(ib, contract, ticks, held)

                def resubscribe() -> None:  # a 1101 dropped the line at IBKR
                    self._book.forget(held)
                    self._book.subscribe(ib, contract, ticks, held)

                job.resubscribe = resubscribe

                def watch(*_: object) -> None:
                    fields = ticker_fields(ticker)
                    if spec.is_complete(row_spec, fields):
                        job.event.set()
                    if row_spec.grace_fields <= fields.keys():
                        job.grace.set()

                ticker.updateEvent += watch
                watch()
                times = QuoteTimes(self._clock.monotonic)
                try:
                    await with_timeout(
                        self._clock, job.event.wait(), row_spec.timeout_s
                    )
                    grace = min(row_spec.grace_s, row_spec.timeout_s - times.release())
                    if grace > 0 and not job.grace.is_set():
                        try:
                            await with_timeout(self._clock, job.grace.wait(), grace)
                        except TimeoutError:
                            grace_ended = True  # release with what the line has
                except TimeoutError:
                    pass  # the timeout: the line answers with what it has
            finally:
                self._jobs.discard(job)
                if ticker is not None and watch is not None:
                    ticker.updateEvent -= watch
                self._pacer.cancel(lambda: self._book.cancel(ib, contract, held))
            got = freshness.drop_stale(con_id, ticker_fields(ticker), sent)
            missing = missing_fields(
                row_spec, ticker, got, job.error[0] if job.error else 0, grace_ended
            )
            log_quote_done(_log, times, row_spec, got, job.error, missing)
            data_type = int(getattr(ticker, "marketDataType", self._data_type))
        answer = partial(
            row,
            sent=sent,
            data_type=data_type,
            fields=tuple(sorted(got.items())),
            missing=missing,
        )
        if spec.is_complete(row_spec, got):
            return answer(spec.quote_status(row_spec, got))
        if job.blocked:  # 10197: the line is cancelled, the item is held
            return answer(_HELD)
        if job.lost or not self._current(generation):
            return answer(spec.STATUS_DISCONNECTED)  # quotes in hand are kept
        if job.error is not None:
            code, text = job.error
            status = spec.classify_error(code).quote_status
            return answer(status, error_code=code, error_text=text)
        return answer(spec.quote_status(row_spec, got))

    # --- dividends --------------------------------------------------------

    async def dividends(
        self,
        keys: Sequence[DividendKey],
        on_reading: Callable[[DividendReading], Awaitable[None]],
    ) -> None:
        """Call on_reading once per key with its tick 456 reading.

        Each conId holds one market-data line while it is read, and keys of
        one conId share one reading; a lost session raises
        ConnectionError. ib_async drops a tick it cannot parse, so such a key
        is answered as a timeout. Any other exception of a key (not a lost
        session, not a BrokerError) answers that key with status error, code 0.
        """

        async def one(key: DividendKey) -> None:
            try:
                ib, generation = self._session()
                con_id = key.con_id
                if con_id <= 0:
                    matches = await self._send_details(
                        generation,
                        lambda: ib.reqContractDetailsAsync(
                            Contract(
                                symbol=key.symbol,
                                secType=key.sec_type,
                                exchange=key.exchange or "SMART",
                                currency=key.currency,
                            )
                        ),
                    )
                    if len(matches) != 1:
                        await on_reading(
                            self._unanswered(
                                key,
                                spec.STATUS_NO_VALUE
                                if not matches
                                else spec.STATUS_ERROR,
                            )
                        )
                        return
                    con_id = matches[0].contract.conId
                reading = replace(
                    await self._flights.run(
                        con_id, _DIVIDEND, partial(self._read_dividend, key, con_id)
                    ),
                    key=key,
                )
            except (ConnectionError, spec.BrokerError):
                raise
            except Exception as exc:  # noqa: BLE001
                _log_failed("dividend_failed", exc, _DIVIDEND_LOG_MAX)
                reading = self._unanswered(key, spec.STATUS_ERROR)
            await on_reading(reading)

        tasks = [asyncio.ensure_future(one(key)) for key in keys]
        try:
            await asyncio.gather(*tasks)
        finally:
            for task in tasks:
                task.cancel()
            await asyncio.gather(*tasks, return_exceptions=True)
            self._sweep_orphans()

    async def _read_dividend(self, key: DividendKey, con_id: int) -> DividendReading:
        async with self._lines.lease():
            await self._pacer.start()
            ib, _ = self._session()
            return await self._until_lost(
                read_dividend(
                    self._clock,
                    key,
                    lambda k, ticks, on_text, on_error: self._subscribe_dividend(
                        ib, k, con_id, ticks, on_text, on_error
                    ),
                )
            )

    def _unanswered(self, key: DividendKey, status: str) -> DividendReading:
        return DividendReading(
            key, status, None, None, None, None, 0, self._clock.now().timestamp()
        )

    def _subscribe_dividend(
        self,
        ib: Any,
        key: DividendKey,
        con_id: int,
        ticks: str,
        on_text: TickText,
        on_error: TickError,
    ) -> Release:
        job = _Job(con_id)
        job.on_error = on_error
        self._jobs.add(job)
        contract = Contract(
            conId=con_id,
            symbol=key.symbol,
            secType=key.sec_type,
            exchange=key.exchange or "SMART",
            currency=key.currency,
        )
        held: list[int] = []
        ticker = self._book.subscribe(ib, contract, ticks, held)

        def watch(*_: object) -> None:
            found = getattr(ticker, "dividends", None)
            if found is not None:
                on_text(_dividend_text(found))

        ticker.updateEvent += watch
        watch()

        def release() -> None:
            self._jobs.discard(job)
            ticker.updateEvent -= watch
            self._pacer.cancel(lambda: self._book.cancel(ib, contract, held))

        return release

    # --- history ----------------------------------------------------------

    async def bars(self, request: HistoryRequest) -> Sequence[HistoryBar]:
        """Return the daily bars of the request, oldest first.

        Paced by the history pacer (HistoryPaced) and the message pacer, and sent
        in the history lane; a lost session raises ConnectionError, a refusal BrokerError.
        """
        key = request.key
        contract = Contract(
            conId=key.con_id,
            symbol=key.symbol,
            secType=key.sec_type,
            exchange=key.exchange or "SMART",
            currency=key.currency,
        )

        async def fetch(words: WireRequest) -> Sequence[HistoryBar]:
            ib, generation = self._session()
            try:
                found = await history_wait(
                    self._clock,
                    self._send_details(
                        generation,
                        lambda: ib.reqHistoricalDataAsync(
                            contract,
                            words.end_date,
                            words.duration,
                            words.bar_size,
                            words.what_to_show,
                            True,
                            words.format_date,
                        ),
                        history=True,
                    ),
                )
            except RequestError as exc:
                raise spec.BrokerError(exc.code, exc.message) from exc
            return [_history_bar(bar) for bar in found]

        return await self._history.bars(request, fetch)


def _history_bar(bar: Any) -> HistoryBar:
    moment = bar.date
    day = moment.isoformat() if hasattr(moment, "isoformat") else str(moment)
    volume = _number(bar.volume)
    return HistoryBar(
        day[:10],
        _decimal_text(float(bar.open)),
        _decimal_text(float(bar.high)),
        _decimal_text(float(bar.low)),
        _decimal_text(float(bar.close)),
        None if volume is None or volume < 0 else _decimal_text(volume),
    )


def _dividend_text(found: Any) -> str:
    """Rebuild the four-value text of tick 456 from the parsed ib_async value."""

    def number(value: float | None) -> str:
        return "" if value is None else _decimal_text(value)

    moment = found.nextDate
    return ",".join(
        (
            number(found.past12Months),
            number(found.next12Months),
            "" if moment is None else moment.strftime("%Y%m%d"),
            number(found.nextAmount),
        )
    )


__all__ = ["IbGateway", "ticker_fields"]

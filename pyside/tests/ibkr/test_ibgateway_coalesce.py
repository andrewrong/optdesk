"""One market-data subscription per conId at a time.

Requests of one kind for one conId share one reqMktData; requests of different
kinds (probe, quote kinds, dividends) for one conId run one after the other,
each judged by its own kind.
"""

from __future__ import annotations

import asyncio
import datetime
from collections.abc import Awaitable, Callable

from ib_async import Dividends
from kit.fakeclock import FakeClock
from test_ibgateway import FakeIb, collect, fill, opened, spin

from optdesk.ibkr import spec
from optdesk.ibkr.api import DividendKey, DividendReading
from optdesk.ibkr.model import QuoteRow, QuoteTarget


def _emit(fake: FakeIb, con_id: int, **values: float) -> None:
    ticker = fake.tickers[con_id]
    fill(ticker, **values)
    ticker.updateEvent.emit(ticker)


def test_concurrent_same_conid_subscribes_once() -> None:
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        first, task_a = await collect(gateway, "snapshot", [71])
        second, task_b = await collect(gateway, "snapshot", [71])
        await spin(50)
        assert fake.subscribed == [71]
        _emit(fake, 71)
        await asyncio.gather(task_a, task_b)
        assert fake.subscribed == [71]
        assert len(first) == 1 and len(second) == 1
        assert first[0].fields and first[0].fields == second[0].fields
        assert first[0].status == second[0].status == "ok"

    asyncio.run(run())


def test_kinds_with_same_ticks_are_serialized_and_judged_by_own_spec() -> None:
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        eod, task_a = await collect(gateway, spec.OPTION_EOD, [71])
        opening, task_b = await collect(gateway, spec.OPTION_OPEN, [71])
        await spin(50)
        assert fake.subscribed == [71]  # the open pull waits, it does not share
        _emit(fake, 71, bid=1.0, ask=1.1, close=1.05)
        await clock.advance(21)
        await spin(50)
        assert eod and not opening
        assert fake.subscribed == [71, 71]
        _emit(fake, 71, bid=2.0, ask=2.1)
        await clock.advance(16)
        await asyncio.gather(task_a, task_b)
        assert len(eod) == 1 and len(opening) == 1
        for rows, kind in ((eod, spec.OPTION_EOD), (opening, spec.OPTION_OPEN)):
            row = rows[0]
            assert row.status == spec.quote_status(
                spec.kind_spec(kind), dict(row.fields)
            )
        assert dict(eod[0].fields)["bid"] == 1.0
        assert dict(opening[0].fields)["bid"] == 2.0

    asyncio.run(run())


def test_probe_and_quote_never_take_each_others_result() -> None:
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        rows, quoting = await collect(gateway, "snapshot", [71])
        await spin(50)
        probing = asyncio.ensure_future(gateway._probe_data([QuoteTarget(71)]))
        await spin(50)
        assert fake.subscribed == [71]  # the probe waits for the quote's line
        fake.autofill = True
        _emit(fake, 71)
        await quoting
        await spin(50)
        assert fake.subscribed == [71, 71]
        await clock.advance(2)
        assert await probing is True
        assert len(rows) == 1 and isinstance(rows[0], QuoteRow)
        assert rows[0].status == "ok"

    asyncio.run(run())


def _keep(
    into: list[DividendReading],
) -> Callable[[DividendReading], Awaitable[None]]:
    async def keep(reading: DividendReading) -> None:
        into.append(reading)

    return keep


def test_dividend_keys_of_one_conid_share_one_line() -> None:
    async def run() -> None:
        gateway, fake = await opened(FakeClock(), lines=1)
        fake.dividends = Dividends(1.0, 2.0, datetime.date(2026, 12, 1), 0.25)
        keys = [
            DividendKey("COST", "STK", "SMART", "USD", 71),
            DividendKey("COST", "STK", "", "USD", 71),
        ]
        readings: list[DividendReading] = []
        await gateway.dividends(keys, _keep(readings))
        assert fake.subscribed == [71]
        assert sorted(r.key.exchange for r in readings) == ["", "SMART"]
        assert {r.status for r in readings} == {"ok"}

    asyncio.run(run())


def test_dividend_waits_for_quote_of_same_conid() -> None:
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        fake.dividends = Dividends(1.0, 2.0, datetime.date(2026, 12, 1), 0.25)
        rows, quoting = await collect(gateway, "snapshot", [71])
        await spin(50)
        readings: list[DividendReading] = []
        key = DividendKey("COST", "STK", "SMART", "USD", 71)
        reading = asyncio.ensure_future(gateway.dividends([key], _keep(readings)))
        await spin(50)
        assert fake.subscribed == [71]  # not two live subscriptions of one conId
        _emit(fake, 71)
        await asyncio.gather(quoting, reading)
        assert fake.subscribed == [71, 71]
        assert [r.status for r in rows] == ["ok"]
        assert [(r.key, r.status) for r in readings] == [(key, "ok")]

    asyncio.run(run())


def test_second_request_waits_for_new_quote() -> None:
    # covers: A1
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        first, task_a = await collect(gateway, "snapshot", [71])
        await spin(50)
        _emit(fake, 71, bid=1.0, ask=1.1)
        await task_a
        assert first[0].status == "ok"
        second, task_b = await collect(gateway, "snapshot", [71])
        await spin(50)
        assert fake.subscribed == [71, 71]
        assert not second  # the old ticker's fields are not an answer
        _emit(fake, 71, bid=2.0, ask=2.1)
        await task_b
        assert dict(second[0].fields)["bid"] == 2.0
        assert second[0].status == "ok"

    asyncio.run(run())


def test_second_request_without_new_tick_is_no_data() -> None:
    # covers: A2
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        _, task_a = await collect(gateway, "snapshot", [71])
        await spin(50)
        _emit(fake, 71, bid=1.0, ask=1.1)
        await task_a
        second, task_b = await collect(gateway, "snapshot", [71])
        await spin(50)
        await clock.advance(60)
        await task_b
        assert second[0].fields == ()
        assert second[0].status != "ok"

    asyncio.run(run())

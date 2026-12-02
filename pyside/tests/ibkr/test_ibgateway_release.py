"""However a quote request ends, the fake ib holds no reqId of it afterwards.

The fake books reqIds as ib_async 2.1 does: one ticker per conId, every reqId
in wrapper.reqId2Ticker, only the latest in wrapper.ticker2ReqId.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Callable

import pytest
from ib_async import Contract
from kit.fakeclock import FakeClock
from test_ibgateway import FakeIb, collect, opened, spin

from optdesk.ibkr import spec
from optdesk.ibkr.mktlines import ReqBook


def _nothing(fake: FakeIb) -> None:
    """No setup before the quote."""


async def _timed_out(
    con_id: int, setup: Callable[[FakeIb], None] = _nothing
) -> tuple[FakeIb, int]:
    clock = FakeClock()
    gateway, fake = await opened(clock, lines=2)
    setup(fake)
    rows, task = await collect(gateway, "snapshot", [con_id])
    await spin(50)
    await clock.advance(21)
    await task
    await spin(50)
    return fake, len(rows)


def test_complete_leaves_no_reqid() -> None:
    async def run() -> FakeIb:
        gateway, fake = await opened(FakeClock(), lines=2)
        fake.autofill = True
        _, task = await collect(gateway, "snapshot", [71])
        await spin(50)
        fake.tickers[71].updateEvent.emit(fake.tickers[71])
        await task
        await spin(50)
        return fake

    fake = asyncio.run(run())
    assert fake.live_req_ids() == []
    assert fake.unknown_cancels == []


def test_timeout_leaves_no_reqid() -> None:
    fake, rows = asyncio.run(_timed_out(71))
    assert (fake.live_req_ids(), rows) == ([], 1)
    assert fake.unknown_cancels == []


def test_disconnect_leaves_no_reqid() -> None:
    async def run() -> FakeIb:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=2)
        _, task = await collect(gateway, "snapshot", [71])
        await spin(50)
        assert fake.live_req_ids() != []
        fake.client.apiEnd.emit()
        await spin(50)
        await clock.advance(spec.RECOVERY_DEADLINE_S)  # never restored
        await task
        await spin(50)
        return fake

    assert asyncio.run(run()).live_req_ids() == []


def test_failed_send_leaves_no_reqid() -> None:
    async def run() -> FakeIb:
        gateway, fake = await opened(FakeClock(), lines=2)
        fake.fail_for[72] = RuntimeError("boom")  # booked by ib_async, then refused
        _, task = await collect(gateway, "snapshot", [72])
        await spin(50)
        await task
        await spin(50)
        return fake

    fake = asyncio.run(run())
    assert fake.subscribed == [72]
    assert fake.live_req_ids() == []


def _stray(fake: FakeIb, con_id: int) -> None:
    """A reqMktData of con_id that nobody cancels, booked as ib_async books it."""
    fake.reqMktData(Contract(conId=con_id, exchange="SMART"), "", False, False)


def test_stray_reqid_of_the_conid_is_cancelled_by_reqid(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level(logging.ERROR, logger="optdesk.ibkr.mktlines")
    fake, _ = asyncio.run(_timed_out(71, lambda f: _stray(f, 71)))
    assert fake.live_req_ids() == []
    assert fake.cancelled_req_ids == [2, 1]  # its own, then the stray by reqId
    assert fake.unknown_cancels == []
    assert [r.getMessage() for r in caplog.records] == [
        "cancel_leftover req_id=1 con_id=71"
    ]


def _book_on(fake: FakeIb) -> ReqBook:
    book = ReqBook()
    book.reset(fake)
    return book


def test_a_late_cancel_takes_only_its_own_reqid() -> None:
    """The leak seen live: a cancel by contract ran after the next reqMktData."""
    fake = FakeIb(FakeClock())
    book = _book_on(fake)
    contract = Contract(conId=71, exchange="SMART")
    first: list[int] = []
    second: list[int] = []
    book.subscribe(fake, contract, "", first)
    book.subscribe(fake, contract, "100,101", second)  # before first's cancel
    book.cancel(fake, contract, first)
    assert fake.live_req_ids() == second == [2]
    book.cancel(fake, contract, second)
    assert fake.live_req_ids() == []
    assert fake.unknown_cancels == []


def test_a_held_reqid_is_no_leftover() -> None:
    fake = FakeIb(FakeClock())
    book = _book_on(fake)
    contract = Contract(conId=71, exchange="SMART")
    running: list[int] = []
    ended: list[int] = []
    book.subscribe(fake, contract, "", running)
    _stray(fake, 71)
    book.subscribe(fake, contract, "", ended)
    book.cancel(fake, contract, ended)
    assert fake.live_req_ids() == running == [1]
    book.cancel(fake, contract, running)
    assert fake.live_req_ids() == []


def test_a_new_session_starts_an_empty_book() -> None:
    old, new = FakeIb(FakeClock()), FakeIb(FakeClock())
    book = _book_on(old)
    contract = Contract(conId=71, exchange="SMART")
    held: list[int] = []
    book.subscribe(old, contract, "", held)
    book.reset(new)
    book.cancel(old, contract, held)  # an old session's cancel: by contract
    assert old.cancelled == [71]
    assert new.cancelled_req_ids == []


def test_orphan_reqids_are_swept_with_error_log_and_count(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level(logging.ERROR, logger="optdesk.ibkr.mktlines")
    fake = FakeIb(FakeClock())
    book = _book_on(fake)
    contract = Contract(conId=71, exchange="SMART")
    running: list[int] = []
    book.subscribe(fake, contract, "", running)
    _stray(fake, 72)
    _stray(fake, 72)
    assert book.in_use() == 3
    assert book.sweep(fake) == 2
    assert fake.live_req_ids() == running == [1]
    assert fake.unknown_cancels == []
    assert book.in_use() == 1
    assert [r.getMessage() for r in caplog.records] == [
        "cancel_orphan con_id=72 count=2 req_ids=[2, 3] in_use=3"
    ]
    assert book.sweep(fake) == 0


def test_quote_batch_end_sweeps_a_stray_of_another_conid(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level(logging.ERROR, logger="optdesk.ibkr.mktlines")
    fake, _ = asyncio.run(_timed_out(71, lambda f: _stray(f, 72)))
    assert fake.live_req_ids() == []
    assert fake.unknown_cancels == []
    orphans = [r.getMessage() for r in caplog.records if "orphan" in r.getMessage()]
    assert len(orphans) == 1
    assert orphans[0].startswith("cancel_orphan con_id=72 count=1 req_ids=[1] ")

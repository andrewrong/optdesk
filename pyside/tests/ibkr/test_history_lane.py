"""History requests wait in their own lane for 50 s; other details requests keep 20 s.

A real IbGateway over a fake ib on a FakeClock. The 30 s gap is read from the
real gateway log of 7011.T (adjustment query sent, then timed out).
"""

from __future__ import annotations

import asyncio
from collections.abc import Awaitable
from datetime import datetime
from pathlib import Path
from typing import Any

import pytest
from ib_async import BarData
from kit.fakeclock import FakeClock
from test_ibgateway import FakeIb, make

from optdesk.ibkr.api import HistoryKey, HistoryRequest, HistoryUnavailable

LOG = Path(__file__).parent / "fixtures" / "ib-gateway-log-7011.txt"


def adjustment_gap_s() -> float:
    """Seconds between the adjustment request and its timeout in the real log."""
    stamps: dict[str, datetime] = {}
    for line in LOG.read_text().splitlines():
        moment = datetime.strptime(line[:23], "%Y-%m-%d %H:%M:%S.%f")
        if "conAdj(" in line:
            stamps["sent"] = moment
        if "Adjustment request failed" in line:
            stamps["failed"] = moment
    return (stamps["failed"] - stamps["sent"]).total_seconds()


class SlowIb(FakeIb):
    """History and chains answer after the given delays; None means never."""

    def __init__(self, clock: FakeClock) -> None:
        super().__init__(clock)
        self.history_delay: float | None = 0.0
        self.chain_delay: float | None = 0.0

    def reqHistoricalDataAsync(self, *args: Any) -> Awaitable[list[BarData]]:
        delay = self.history_delay

        async def answer() -> list[BarData]:
            if delay is None:
                await asyncio.Event().wait()
            else:
                await self.clock.sleep(delay)
            return [
                BarData(
                    date=datetime(2026, 12, 18),
                    open=1.0,
                    high=2.0,
                    low=0.5,
                    close=1.5,
                    volume=100,
                )
            ]

        return answer()

    def reqSecDefOptParamsAsync(self, *args: Any) -> Awaitable[list[Any]]:
        delay = self.chain_delay

        async def answer() -> list[Any]:
            if delay is None:
                await asyncio.Event().wait()
            else:
                await self.clock.sleep(delay)
            return []

        return answer()


REQUEST = HistoryRequest(
    HistoryKey("7011", "STK", "SMART", "JPY", 13905782), "option_implied_vol", 5, ""
)


async def open_gateway(clock: FakeClock) -> tuple[Any, SlowIb]:
    gateway, _ = make(clock)
    fake = SlowIb(clock)
    gateway._make_ib = lambda: fake
    await gateway.open_session()
    return gateway, fake


def test_history_answer_after_30s_is_returned() -> None:
    # covers: A1
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await open_gateway(clock)
        fake.history_delay = adjustment_gap_s()
        assert 29 < fake.history_delay < 31
        task = asyncio.ensure_future(gateway.bars(REQUEST))
        await clock.advance(fake.history_delay + 1)
        bars = await task
        assert [(b.day, b.close) for b in bars] == [("2026-12-18", "1.5")]

    asyncio.run(run())


def test_history_timeout_leaves_details_lane_open() -> None:
    # covers: A2
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await open_gateway(clock)
        fake.history_delay = None
        task = asyncio.ensure_future(gateway.bars(REQUEST))
        await clock.advance(49)
        assert not task.done()
        await clock.advance(2)
        with pytest.raises(HistoryUnavailable):
            await task
        chains = asyncio.ensure_future(
            gateway.chains(sec_type="STK", symbol="SPY", con_id=756733)
        )
        for _ in range(20):
            await asyncio.sleep(0)
        assert chains.done() and await chains == []

    asyncio.run(run())


def test_details_request_still_times_out_at_20s() -> None:
    # covers: A3
    # No-Red: the details lane already times out at 20 s; this test protects it
    async def run() -> None:
        clock = FakeClock()
        gateway, fake = await open_gateway(clock)
        fake.chain_delay = None
        task = asyncio.ensure_future(
            gateway.chains(sec_type="STK", symbol="SPY", con_id=756733)
        )
        await clock.advance(19)
        assert not task.done()
        await clock.advance(2)
        with pytest.raises(TimeoutError):
            await task

    asyncio.run(run())

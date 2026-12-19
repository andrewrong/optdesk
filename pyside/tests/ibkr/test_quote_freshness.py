"""A quote whose market time is older than its request is no live price."""

from __future__ import annotations

import asyncio
import logging
from datetime import timedelta

import pytest
from kit.fakeclock import FakeClock
from test_ibgateway import collect, fill, opened, spin

from optdesk.ibkr import spec
from optdesk.ibkr.model import QuoteRow


def _quote_at(offset_s: float) -> tuple[QuoteRow, ...]:
    """One snapshot of con 5 whose ticker time is `offset_s` after the request."""

    async def run() -> tuple[QuoteRow, ...]:
        clock = FakeClock()
        gateway, fake = await opened(clock, lines=1)
        rows, task = await collect(gateway, "snapshot", [5])
        await spin(50)
        ticker = fake.tickers[5]
        fill(ticker, bid=1.0, ask=1.1)
        ticker.time = clock.now() + timedelta(seconds=offset_s)
        ticker.updateEvent.emit(ticker)
        await spin(50)
        await clock.advance(21)
        await task
        return tuple(rows)

    return asyncio.run(run())


def test_quote_older_than_request_is_refused(
    caplog: pytest.LogCaptureFixture,
) -> None:
    # covers: A1
    with caplog.at_level(logging.WARNING):
        (row,) = _quote_at(-6)
    assert row.status == spec.STATUS_NO_DATA
    assert row.fields == ()
    warned = [r.getMessage() for r in caplog.records if r.levelno == logging.WARNING]
    assert any("con_id=5" in m and "6" in m for m in warned), warned


def test_quote_after_request_is_returned() -> None:
    # covers: A2
    (row,) = _quote_at(0)
    fields = dict(row.fields)
    assert fields["bid"] == 1.0
    assert fields["ask"] == 1.1
    assert "event_ts" in fields


def test_quote_within_five_seconds_before_request_is_returned() -> None:
    (row,) = _quote_at(-5)
    assert dict(row.fields)["bid"] == 1.0

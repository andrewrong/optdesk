"""One item of a quote batch over a lost session: retry it until the batch deadline.

An item that ends `disconnected` waits for the session to come back, with the
cancels of its old line sent, and is asked again on the session as it is then.
It never ends `no_data` or not listed on account of a lost session: at the
deadline it keeps the status `disconnected`, with the fields it had received.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Awaitable, Callable, Sequence
from dataclasses import replace
from functools import partial
from typing import Any

from ib_async import Contract

from optdesk.ibkr import spec
from optdesk.ibkr.missing import ticker_fields
from optdesk.ibkr.mktlines import Flights, ReqBook
from optdesk.ibkr.model import QuoteRow, QuoteTarget
from optdesk.ibkr.pacing import LineBudget
from optdesk.ibkr.timing import Clock


async def settle_item(
    *,
    clock: Clock,
    deadline: float,
    try_once: Callable[[], Awaitable[QuoteRow]],
    connected: Callable[[], bool],
    losses: Callable[[], int],
    release: Callable[[], Awaitable[None]],
) -> QuoteRow:
    """Ask until the item is answered or the deadline passes; return its row."""
    kept: QuoteRow | None = None  # the most fields any try received
    while True:
        before = losses()
        row = await try_once()
        if row.fields and (kept is None or len(row.fields) > len(kept.fields)):
            kept = row
        if row.status != spec.STATUS_DISCONNECTED or row.error_code:
            return row
        if losses() == before and connected():
            return row  # not a lost session (a 10197 deadline): nothing to wait for
        if not await _wait_connected(clock, connected, deadline):
            break
        await release()
    if row.fields or kept is None:
        return row
    return replace(row, fields=kept.fields, missing=kept.missing)


async def _wait_connected(
    clock: Clock, connected: Callable[[], bool], deadline: float
) -> bool:
    while not connected():
        if clock.monotonic() >= deadline:
            return False
        await clock.sleep(spec.RECOVERY_POLL_S)
    return True


_log = logging.getLogger("optdesk.ibkr.ibgateway")  # the lines read as the gateway's
_PROBE = ("probe",)  # what a flight shares: one kind of caller only


async def probe_data(
    clock: Clock,
    flights: Flights,
    book: ReqBook,
    ib: Any,
    targets: Sequence[QuoteTarget],
) -> bool:
    """After a 10197: one underlying and one option each get a line and look for a tick."""
    contracts = [
        Contract(conId=t.con_id, exchange=t.exchange or "SMART")
        for t in spec.probe_targets(targets)
    ]

    async def look(contract: Contract) -> bool:
        held: list[int] = []
        ticker = book.subscribe(ib, contract, "", held)
        try:
            return await spec.look_until(clock, lambda: bool(ticker_fields(ticker)))
        finally:
            book.cancel(ib, contract, held)

    results = await asyncio.gather(
        *(flights.run(c.conId, _PROBE, partial(look, c)) for c in contracts)
    )
    return all(results)


def log_batch_lines(kind: str, lines: LineBudget) -> None:
    """The line peak of a batch that ended, the limit now, and the seconds waited for it."""
    peak, waited = lines.take_stats()
    fmt = "quote_batch_lines kind=%s peak=%d limit=%d limit_wait_s=%.3f"
    _log.info(fmt, kind, peak, lines.limit, waited)


def log_retry(con_id: int, in_use: int, lines: LineBudget) -> None:
    """A retry starts: the lines in use (the old ones released) and the limit."""
    _log.info("quote_retry con_id=%d in_use=%d limit=%d", con_id, in_use, lines.limit)

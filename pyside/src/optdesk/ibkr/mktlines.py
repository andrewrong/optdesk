"""The market-data lines of one gateway: one subscription per conId, and its reqIds.

ib_async keeps one ticker per conId whatever the generic ticks, and in
wrapper.ticker2ReqId["mktData"] one current reqId per ticker: a second
reqMktData of a conId replaces the earlier reqId there, and ib.cancelMktData
cancels only the current one. Every reqId stays in wrapper.reqId2Ticker, a map
that only grows within a session (a new session gets a new one).

Flights lets only one request of a conId subscribe at a time. ReqBook reads
the reqIds each reqMktData booked from reqId2Ticker, cancels a request's own
reqIds by reqId, and then cancels any other reqId of the conId that no running
request holds; its log record is `cancel_leftover` (ERROR, one per reqId).
"""

from __future__ import annotations

import asyncio
import contextlib
import dataclasses
import logging
from collections.abc import Awaitable, Callable, Hashable, Sequence
from itertools import islice
from typing import Any

from ib_async import Ticker

_log = logging.getLogger(__name__)


class _Flight:
    """The one market-data subscription of a conId in flight.

    Only a caller with the same share (the same kind of request) takes its
    result; ib_async would orphan the reqId of another kind's subscription.
    """

    def __init__(self, share: Hashable) -> None:
        self.share = share
        self.done: asyncio.Future[Any] = asyncio.get_running_loop().create_future()
        self.done.add_done_callback(lambda f: f.cancelled() or f.exception())


class Flights:
    """One subscribing work per conId at a time."""

    def __init__(self) -> None:
        self._flights: dict[int, _Flight] = {}

    async def run[T](
        self, con_id: int, share: Hashable, work: Callable[[], Awaitable[T]]
    ) -> T:
        """Run work, which subscribes con_id, while no other work of con_id runs.

        A caller that finds a flight of the same share takes its result (or its
        exception) and never subscribes; one of another share waits for the
        flight to end and then runs its own work. If the owner is cancelled, a
        waiting caller runs its own work. Leases are taken inside work, so a
        waiter holds none.
        """
        while (flight := self._flights.get(con_id)) is not None:
            if flight.share != share:
                await asyncio.wait({flight.done})  # serialized, not shared
                continue
            try:
                return await asyncio.shield(flight.done)
            except asyncio.CancelledError:
                if not flight.done.cancelled():
                    raise  # this waiter itself was cancelled
        flight = _Flight(share)
        self._flights[con_id] = flight
        try:
            result = await work()
        except asyncio.CancelledError:
            flight.done.cancel()
            raise
        except BaseException as exc:
            flight.done.set_exception(exc)
            raise
        else:
            flight.done.set_result(result)
            return result
        finally:
            if self._flights.get(con_id) is flight:
                del self._flights[con_id]


def _booked(ib: Any) -> dict[int, Any] | None:
    found = getattr(getattr(ib, "wrapper", None), "reqId2Ticker", None)
    return found if isinstance(found, dict) else None


def _current(ib: Any, ticker: Any) -> int:
    books = getattr(getattr(ib, "wrapper", None), "ticker2ReqId", None)
    try:
        return int(books["mktData"].get(ticker, 0)) if books is not None else 0
    except (KeyError, TypeError):
        return 0


class ReqBook:
    """The reqIds of one session's market data not yet cancelled.

    Every reqId ib_async books in reqId2Ticker is read in order; one booked by
    subscribe goes into the caller's held list and stays held until that
    caller's cancel runs (which the pacer may send later), so the leftover
    check never takes a running request's line for an orphan. One booked any
    other way is held by nobody.
    """

    def __init__(self) -> None:
        self._ib: Any = None
        self._read: tuple[dict[int, Any] | None, int] = (None, 0)  # map, entries read
        self._open: dict[int, int] = {}  # reqId -> conId
        self._held: set[int] = set()

    def reset(self, ib: Any) -> None:
        """A new session: the reqIds of the old one went with its socket."""
        self._ib, self._read, self._open, self._held = ib, (None, 0), {}, set()

    def _take(self, ib: Any, held: list[int] | None) -> None:
        """Read the reqIds booked since the last read; held takes them, if given."""
        booked = _booked(ib)
        if booked is None or ib is not self._ib:
            return
        seen, count = self._read
        count = count if booked is seen else 0  # ib_async renews it per session
        fresh = list(islice(reversed(booked), len(booked) - count))
        self._read = (booked, len(booked))
        for req_id in reversed(fresh):
            self._open[req_id] = getattr(booked[req_id].contract, "conId", 0)
            if held is not None:
                self._held.add(req_id)
                held.append(req_id)

    def subscribe(self, ib: Any, contract: Any, ticks: str, held: list[int]) -> Any:
        """ib.reqMktData, adding the reqId it booked to held.

        ib_async books the reqId before it sends, so a send that raises still
        leaves one to cancel.
        """
        self._take(ib, None)
        _clear_stale_ticker(ib, contract)
        try:
            return ib.reqMktData(contract, ticks, False, False)
        finally:
            self._take(ib, held)

    def forget(self, held: list[int]) -> None:
        """A 1101: the lines of held are gone at IBKR; nothing to cancel."""
        for req_id in held:
            self._open.pop(req_id, None)
            self._held.discard(req_id)
        held.clear()

    def cancel(self, ib: Any, contract: Any, held: Sequence[int]) -> None:
        """Cancel held by reqId, then every other reqId of the conId none holds."""
        with contextlib.suppress(ConnectionError):  # the session is gone, its lines too
            if ib is not self._ib or _booked(ib) is None:  # no book to go by
                ib.cancelMktData(contract)
                return
            self._take(ib, None)
            self._held.difference_update(held)
            for req_id in held:
                if self._open.pop(req_id, None) is not None:
                    self._send_cancel(ib, req_id)
            for req_id, con_id in list(self._open.items()):
                if con_id == contract.conId and req_id not in self._held:
                    _log.error("cancel_leftover req_id=%d con_id=%d", req_id, con_id)
                    del self._open[req_id]
                    self._send_cancel(ib, req_id)

    def in_use(self) -> int:
        """How many reqIds of this session are subscribed and not yet cancelled."""
        if self._ib is not None:
            self._take(self._ib, None)
        return len(self._open)

    def sweep(self, ib: Any) -> int:
        """Cancel by reqId every open reqId no running request holds.

        Run when a request or batch ends. Logs one ERROR per conId with the
        number of reqIds, and returns how many it cancelled.
        """
        if ib is not self._ib or _booked(ib) is None:
            return 0
        self._take(ib, None)
        orphans: dict[int, list[int]] = {}
        for req_id, con_id in self._open.items():
            if req_id not in self._held:
                orphans.setdefault(con_id, []).append(req_id)
        for con_id, req_ids in orphans.items():
            _log.error(
                "cancel_orphan con_id=%d count=%d req_ids=%s in_use=%d",
                con_id,
                len(req_ids),
                req_ids,
                len(self._open),
            )
            for req_id in req_ids:
                del self._open[req_id]
                with contextlib.suppress(ConnectionError):
                    self._send_cancel(ib, req_id)
        return sum(len(ids) for ids in orphans.values())

    @staticmethod
    def _send_cancel(ib: Any, req_id: int) -> None:
        booked = _booked(ib) or {}
        ticker = booked.get(req_id)
        if ticker is not None and _current(ib, ticker) == req_id:
            ib.cancelMktData(ticker.contract)  # ib_async drops it from its book too
        else:
            ib.client.cancelMktData(req_id)


def _clear_stale_ticker(ib: Any, contract: Any) -> None:
    """Empty the ticker an earlier subscription of this contract left behind.

    ib_async keeps a Ticker after cancelMktData and hands the same object to
    the next reqMktData with its fields; a new request must start from none.
    The object stays (cancels and handlers find it), only its values go.
    """
    books = getattr(getattr(ib, "wrapper", None), "tickers", None)
    old = books.get(hash(contract)) if isinstance(books, dict) else None
    if not isinstance(old, Ticker):
        return
    fresh = Ticker(contract=old.contract)
    for field in dataclasses.fields(old):
        if field.name != "contract":
            setattr(old, field.name, getattr(fresh, field.name))

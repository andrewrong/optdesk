"""Tests of RefBarsService and RefEarningsService over a real aio server on a Unix socket."""

from __future__ import annotations

import asyncio
import datetime
import sqlite3
import threading
from collections.abc import Awaitable, Callable
from types import SimpleNamespace
from typing import Any
from zoneinfo import ZoneInfo

import grpc
import grpc.aio
import pytest
from kit.sockdir import short_socket_dir

from optdesk.contracts import api as pb
from optdesk.refbars.api import Clock
from optdesk.refbars.rpc import RefBarsServicer
from optdesk.refearn.rpc import RefEarningsServicer

_NY = ZoneInfo("America/New_York")


class _Clock(Clock):
    def monotonic(self) -> float:
        return 0.0

    def sleep(self, seconds: float) -> None:
        pass


class _Yf:
    """Stands in for the yfinance module: every symbol reports one date."""

    def __init__(self) -> None:
        self.config = SimpleNamespace(debug=SimpleNamespace(hide_exceptions=True))

    def set_tz_cache_location(self, path: str) -> None:
        pass

    def Ticker(self, symbol: str) -> Any:
        frame = SimpleNamespace(index=[datetime.datetime(2099, 1, 5, 16)])
        return SimpleNamespace(
            history=lambda **_: SimpleNamespace(empty=True),
            calendar={"Earnings Date": [datetime.date(2099, 1, 5)]},
            get_earnings_dates=lambda limit: frame,
        )


def _serve_and_call(
    add: Callable[[grpc.aio.Server], None],
    call: Callable[[grpc.aio.Channel], Awaitable[Any]],
) -> Any:
    async def go() -> Any:
        with short_socket_dir() as home:
            server = grpc.aio.server()
            add(server)
            server.add_insecure_port(f"unix:{home / 'r.sock'}")
            await server.start()
            try:
                async with grpc.aio.insecure_channel(f"unix:{home / 'r.sock'}") as ch:
                    return await call(ch)
            finally:
                await server.stop(grace=0)

    return asyncio.run(go())


def _add_bars(server: grpc.aio.Server) -> None:
    pb.add_RefBarsServiceServicer_to_server(
        RefBarsServicer(yf=_Yf, clock=_Clock()), server
    )


def _add_earn(server: grpc.aio.Server) -> None:
    pb.add_RefEarningsServiceServicer_to_server(
        RefEarningsServicer(yf=_Yf, clock=_Clock()), server
    )


def test_refbars_rpc_refuses_more_than_ten_pairs() -> None:
    request = pb.RefBarsRequest(
        pairs=[pb.RefPair(symbol="AAPL", currency="USD")] * 11,
        from_day="2024-01-02",
        to_day="2024-01-03",
        deadline_seconds=60,
    )
    with pytest.raises(grpc.aio.AioRpcError) as caught:
        _serve_and_call(
            _add_bars, lambda ch: pb.RefBarsServiceStub(ch).RefBars(request)
        )
    assert caught.value.code() == grpc.StatusCode.INVALID_ARGUMENT


def test_refbars_rpc_answers_every_pair_in_order() -> None:
    request = pb.RefBarsRequest(
        pairs=[
            pb.RefPair(symbol="AAPL", currency="USD"),
            pb.RefPair(symbol="MSFT", currency="USD"),
        ],
        from_day="2024-01-02",
        to_day="2024-01-03",
        deadline_seconds=60,
    )
    resp = _serve_and_call(
        _add_bars, lambda ch: pb.RefBarsServiceStub(ch).RefBars(request)
    )
    assert [r.symbol for r in resp.results] == ["AAPL", "MSFT"]
    assert [r.error_code for r in resp.results] == ["no_data", "no_data"]


def test_refearn_rpc_gives_the_dates_of_the_symbol() -> None:
    request = pb.RefEarningsRequest(
        symbols=[pb.RefPair(symbol="AAPL", currency="USD")],
        from_day="2024-01-02",
        deadline_seconds=60,
    )
    resp = _serve_and_call(
        _add_earn, lambda ch: pb.RefEarningsServiceStub(ch).RefEarnings(request)
    )
    assert [r.symbol for r in resp.results] == ["AAPL"]
    assert resp.results[0].error_code == ""
    assert list(resp.results[0].dates) == ["2099-01-05"]


def test_refearn_rpc_bad_day_is_invalid_argument() -> None:
    request = pb.RefEarningsRequest(
        symbols=[pb.RefPair(symbol="AAPL", currency="USD")],
        from_day="nope",
        deadline_seconds=60,
    )
    with pytest.raises(grpc.aio.AioRpcError) as caught:
        _serve_and_call(
            _add_earn, lambda ch: pb.RefEarningsServiceStub(ch).RefEarnings(request)
        )
    assert caught.value.code() == grpc.StatusCode.INVALID_ARGUMENT


class _SharedCacheYf:
    """Stands in for the yfinance module with its one process-wide tz cache connection.

    Like yfinance, set_tz_cache_location closes the connection every thread shares and opens a
    new one. Each read takes the open connection, waits until every request of the test is
    inside a read, then uses it; a connection closed meanwhile raises the sqlite error yfinance
    raises ("Cannot operate on a closed database.").
    """

    def __init__(self, readers: int) -> None:
        self.config = SimpleNamespace(debug=SimpleNamespace(hide_exceptions=True))
        self.exceptions = SimpleNamespace(
            YFRateLimitError=_NeverRaised,
            YFPricesMissingError=_NeverRaised,
            YFTzMissingError=_NeverRaised,
        )
        self._lock = threading.Lock()
        self._conn = {"open": True}
        self._all_inside = threading.Barrier(readers, timeout=30)
        self.locations: list[str] = []

    def set_tz_cache_location(self, path: str) -> None:
        with self._lock:
            self._conn["open"] = False
            self._conn = {"open": True}
            self.locations.append(path)

    def _read(self) -> None:
        with self._lock:
            conn = self._conn
        self._all_inside.wait()
        if not conn["open"]:
            raise sqlite3.OperationalError("Cannot operate on a closed database.")

    def Ticker(self, symbol: str) -> Any:
        yf = self

        class _Ticker:
            def history(self, **_: Any) -> Any:
                yf._read()
                return _OneBar()

            @property
            def calendar(self) -> Any:
                yf._read()
                return {"Earnings Date": [datetime.date(2099, 1, 5)]}

            def get_earnings_dates(self, limit: int) -> Any:
                return SimpleNamespace(index=[])

        return _Ticker()


class _NeverRaised(Exception):
    pass


class _Column:
    def __init__(self, value: float) -> None:
        self._value = value

    def items(self) -> list[tuple[datetime.datetime, float]]:
        return [(datetime.datetime(2024, 1, 2, 16, tzinfo=_NY), self._value)]


class _OneBar:
    """A history frame of one bar on 2024-01-02."""

    columns = ("Open", "High", "Low", "Close", "Adj Close", "Volume")
    empty = False

    def __getitem__(self, name: str) -> _Column:
        return _Column(100.0)


_MOVED = (
    "a served request set the process-wide tz cache location; the server sets it once at "
    "startup and requests must leave it alone"
)
_LOST = "a concurrent request lost the shared tz cache and was not answered ok"


def _bars_request(symbol: str) -> pb.RefBarsRequest:
    return pb.RefBarsRequest(
        pairs=[pb.RefPair(symbol=symbol, currency="USD")],
        from_day="2024-01-02",
        to_day="2024-01-02",
        deadline_seconds=60,
    )


def _earn_request(symbol: str) -> pb.RefEarningsRequest:
    return pb.RefEarningsRequest(
        symbols=[pb.RefPair(symbol=symbol, currency="USD")],
        from_day="2024-01-02",
        deadline_seconds=60,
    )


def test_concurrent_requests_share_one_cache(capfd: pytest.CaptureFixture[str]) -> None:
    # covers: A1
    symbols = ["AAPL", "MSFT", "NVDA", "AMZN"]
    yf = _SharedCacheYf(readers=len(symbols))

    def add(server: grpc.aio.Server) -> None:
        pb.add_RefBarsServiceServicer_to_server(
            RefBarsServicer(yf=lambda: yf, clock=_Clock()), server
        )

    async def call(ch: grpc.aio.Channel) -> list[Any]:
        stub = pb.RefBarsServiceStub(ch)
        return list(
            await asyncio.gather(*(stub.RefBars(_bars_request(s)) for s in symbols))
        )

    responses = _serve_and_call(add, call)
    capfd.readouterr()  # the servicers print their failures to stderr; the asserts below report them
    assert yf.locations == [], _MOVED
    results = [r for resp in responses for r in resp.results]
    assert [r.symbol for r in results] == symbols
    assert [r.error_code for r in results] == [""] * len(symbols), _LOST
    assert all(
        [(b.session_day, b.close) for b in r.bars] == [("2024-01-02", "100.0000")]
        for r in results
    )


def test_concurrent_earnings_requests_share_one_cache(
    capfd: pytest.CaptureFixture[str],
) -> None:
    # covers: A1
    bars_symbols = ["AAPL", "MSFT"]
    earn_symbols = ["NVDA", "AMZN", "META"]
    yf = _SharedCacheYf(readers=len(bars_symbols) + len(earn_symbols))

    def add(server: grpc.aio.Server) -> None:
        pb.add_RefBarsServiceServicer_to_server(
            RefBarsServicer(yf=lambda: yf, clock=_Clock()), server
        )
        pb.add_RefEarningsServiceServicer_to_server(
            RefEarningsServicer(yf=lambda: yf, clock=_Clock()), server
        )

    async def call(ch: grpc.aio.Channel) -> tuple[list[Any], list[Any]]:
        bars, earn = pb.RefBarsServiceStub(ch), pb.RefEarningsServiceStub(ch)
        replies = await asyncio.gather(
            *(earn.RefEarnings(_earn_request(s)) for s in earn_symbols),
            *(bars.RefBars(_bars_request(s)) for s in bars_symbols),
        )
        return list(replies[: len(earn_symbols)]), list(replies[len(earn_symbols) :])

    earn_replies, bars_replies = _serve_and_call(add, call)
    capfd.readouterr()  # the servicers print their failures to stderr; the asserts below report them
    assert yf.locations == [], _MOVED
    earn_results = [r for resp in earn_replies for r in resp.results]
    bars_results = [r for resp in bars_replies for r in resp.results]
    assert [(r.symbol, r.error_code, list(r.dates)) for r in earn_results] == [
        (s, "", ["2099-01-05"]) for s in earn_symbols
    ], _LOST
    assert [(r.symbol, r.error_code) for r in bars_results] == [
        (s, "") for s in bars_symbols
    ], _LOST

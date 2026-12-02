"""Tests of RefBarsService and RefEarningsService over a real aio server on a Unix socket."""

from __future__ import annotations

import asyncio
import datetime
from collections.abc import Awaitable, Callable
from types import SimpleNamespace
from typing import Any

import grpc
import grpc.aio
import pytest
from kit.sockdir import short_socket_dir

from optdesk.contracts import api as pb
from optdesk.refbars.api import Clock
from optdesk.refbars.rpc import RefBarsServicer
from optdesk.refearn.rpc import RefEarningsServicer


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

"""RefBarsService: what `python -m optdesk.refbars` answers, over gRPC.

No fetch logic lives here: the request becomes the JSON of the command, optdesk.refbars.cli.run
answers it with the real yfinance module, and the answer becomes the reply.
Generated types are imported through optdesk.contracts.api only.
"""

from __future__ import annotations

import asyncio
import io
import json
import threading
import time
from collections.abc import Callable
from typing import Any

import grpc

from optdesk.contracts import api as pb
from optdesk.refbars.api import Clock
from optdesk.refbars.cli import run


class SystemClock:
    """The clock of the command."""

    def monotonic(self) -> float:
        return time.monotonic()

    def sleep(self, seconds: float) -> None:
        threading.Event().wait(seconds)


def _yfinance() -> Any:
    import yfinance

    return yfinance


def _request_json(request: pb.RefBarsRequest) -> str:
    body: dict[str, Any] = {
        "pairs": [{"symbol": p.symbol, "currency": p.currency} for p in request.pairs],
        "from_day": request.from_day,
        "to_day": request.to_day,
    }
    if request.with_actions:
        body["with_actions"] = True
    if request.adjusted:
        body["adjusted"] = True
    return json.dumps(body)


def _action(raw: dict[str, str]) -> pb.RefAction:
    return pb.RefAction(day=raw["day"], value=raw["value"])


def _result(raw: dict[str, Any]) -> pb.RefBarsResult:
    return pb.RefBarsResult(
        symbol=raw["symbol"],
        currency=raw["currency"],
        error_code=raw["error_code"],
        bars=[pb.RefBar(**bar) for bar in raw["bars"]],
        dividends=[_action(a) for a in raw.get("dividends", [])],
        splits=[_action(a) for a in raw.get("splits", [])],
    )


class RefBarsServicer(pb.RefBarsServiceServicer):
    """Answers RefBars with the command code; a refused request is INVALID_ARGUMENT."""

    def __init__(
        self,
        yf: Callable[[], Any] = _yfinance,
        clock: Clock | None = None,
    ) -> None:
        self._yf = yf
        self._clock = clock or SystemClock()

    def _answer(self, request: pb.RefBarsRequest) -> tuple[int, str, str]:
        out, err = io.StringIO(), io.StringIO()
        code = run(
            ["--deadline", str(request.deadline_seconds)],
            io.StringIO(_request_json(request)),
            out,
            err,
            self._clock,
            self._yf(),
        )
        return code, out.getvalue(), err.getvalue()

    async def RefBars(
        self, request: pb.RefBarsRequest, context: Any
    ) -> pb.RefBarsResponse:
        code, out, err = await asyncio.to_thread(self._answer, request)
        if code != 0:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, err.strip())
        return pb.RefBarsResponse(
            results=[_result(r) for r in json.loads(out)["results"]]
        )


def add_refbars_service(server: grpc.aio.Server) -> None:
    """Register RefBarsService on server."""
    pb.add_RefBarsServiceServicer_to_server(RefBarsServicer(), server)

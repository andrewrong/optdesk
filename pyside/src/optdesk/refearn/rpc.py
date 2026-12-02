"""RefEarningsService: what `python -m optdesk.refearn` answers, over gRPC.

No fetch logic lives here: the request becomes the JSON of the command, optdesk.refearn.cli.run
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
from optdesk.refearn.cli import run


class SystemClock:
    """The clock of the command."""

    def monotonic(self) -> float:
        return time.monotonic()

    def sleep(self, seconds: float) -> None:
        threading.Event().wait(seconds)


def _yfinance() -> Any:
    import yfinance

    return yfinance


def _request_json(request: pb.RefEarningsRequest) -> str:
    return json.dumps(
        {
            "symbols": [
                {"symbol": s.symbol, "currency": s.currency} for s in request.symbols
            ],
            "from_day": request.from_day,
        }
    )


class RefEarningsServicer(pb.RefEarningsServiceServicer):
    """Answers RefEarnings with the command code; a refused request is INVALID_ARGUMENT."""

    def __init__(
        self,
        yf: Callable[[], Any] = _yfinance,
        clock: Clock | None = None,
    ) -> None:
        self._yf = yf
        self._clock = clock or SystemClock()

    def _answer(self, request: pb.RefEarningsRequest) -> tuple[int, str, str]:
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

    async def RefEarnings(
        self, request: pb.RefEarningsRequest, context: Any
    ) -> pb.RefEarningsResponse:
        code, out, err = await asyncio.to_thread(self._answer, request)
        if code != 0:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, err.strip())
        return pb.RefEarningsResponse(
            results=[pb.RefEarningsResult(**r) for r in json.loads(out)["results"]]
        )


def add_refearn_service(server: grpc.aio.Server) -> None:
    """Register RefEarningsService on server."""
    pb.add_RefEarningsServiceServicer_to_server(RefEarningsServicer(), server)

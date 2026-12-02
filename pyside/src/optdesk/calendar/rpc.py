"""CalendarService: the session days of optdesk.calendar.generate over gRPC.

No calendar logic lives here; the rows are the ones `python -m optdesk.calendar` writes.
Generated types are imported through optdesk.contracts.api only.
"""

from __future__ import annotations

import asyncio
import datetime
from collections.abc import Callable
from typing import Any

import grpc

from optdesk.calendar.api import CalendarFile, GenerateError
from optdesk.calendar.generate import build_file
from optdesk.contracts import api as pb

Builder = Callable[
    [list[str], datetime.date, datetime.date, datetime.datetime], CalendarFile
]


def _instant(moment: datetime.datetime) -> str:
    return moment.astimezone(datetime.UTC).strftime("%Y-%m-%dT%H:%M:%SZ")


def _day(text: str) -> datetime.date:
    value = datetime.datetime.strptime(text, "%Y-%m-%d").date()
    if value.isoformat() != text:
        raise ValueError(text)
    return value


def _utcnow() -> datetime.datetime:
    return datetime.datetime.now(datetime.UTC)


class CalendarServicer(pb.CalendarServiceServicer):
    """Answers SessionDays from build_file; a bad request is INVALID_ARGUMENT."""

    def __init__(
        self,
        build: Builder = build_file,
        now: Callable[[], datetime.datetime] = _utcnow,
    ) -> None:
        self._build = build
        self._now = now

    async def SessionDays(
        self, request: pb.SessionDaysRequest, context: Any
    ) -> pb.SessionDaysResponse:
        try:
            first, last = _day(request.from_day), _day(request.to_day)
        except ValueError:
            await context.abort(
                grpc.StatusCode.INVALID_ARGUMENT, "days must be YYYY-MM-DD"
            )
        try:
            file = await asyncio.to_thread(
                self._build, [request.calendar_id], first, last, self._now()
            )
        except GenerateError as exc:
            await context.abort(grpc.StatusCode.INVALID_ARGUMENT, str(exc))
        p = file.provenance
        return pb.SessionDaysResponse(
            generator_version=p.generator_version,
            source_library_version=p.source_library_version,
            generated_at=p.generated_at,
            days=[
                pb.SessionDay(
                    calendar_id=r.calendar_id,
                    day=r.session_day.isoformat(),
                    is_session=r.is_session,
                    early_close=r.early_close,
                    open_at=_instant(r.open_at),
                    close_at=_instant(r.close_at),
                )
                for r in file.rows
            ],
        )


def add_calendar_service(server: grpc.aio.Server) -> None:
    """Register CalendarService on server."""
    pb.add_CalendarServiceServicer_to_server(CalendarServicer(), server)

"""Tests of CalendarService over a real aio server on a Unix socket."""

from __future__ import annotations

import asyncio
import datetime

import grpc
import grpc.aio
import pytest
from kit.sockdir import short_socket_dir

from optdesk.calendar.generate import GENERATOR_VERSION
from optdesk.calendar.rpc import add_calendar_service
from optdesk.contracts import api as pb


def _call(request: pb.SessionDaysRequest) -> pb.SessionDaysResponse:
    """Serve CalendarService on a Unix socket, make the one call, stop."""

    async def go() -> pb.SessionDaysResponse:
        with short_socket_dir() as home:
            server = grpc.aio.server()
            add_calendar_service(server)
            server.add_insecure_port(f"unix:{home / 'c.sock'}")
            await server.start()
            try:
                async with grpc.aio.insecure_channel(f"unix:{home / 'c.sock'}") as ch:
                    return await pb.CalendarServiceStub(ch).SessionDays(request)
            finally:
                await server.stop(grace=0)

    return asyncio.run(go())


def _request(calendar: str, first: str, last: str) -> pb.SessionDaysRequest:
    return pb.SessionDaysRequest(calendar_id=calendar, from_day=first, to_day=last)


def test_calendar_rpc_rows_of_a_week_with_a_holiday() -> None:
    # 2024-11-28 is Thanksgiving, 2024-11-29 an early close, 30th a Saturday.
    resp = _call(_request("XNYS", "2024-11-27", "2024-11-30"))
    assert resp.generator_version == GENERATOR_VERSION
    assert resp.source_library_version
    assert [d.day for d in resp.days] == [
        "2024-11-27",
        "2024-11-28",
        "2024-11-29",
        "2024-11-30",
    ]
    wed, thu, fri, sat = resp.days
    assert (wed.is_session, wed.early_close) == (True, False)
    assert wed.open_at == "2024-11-27T14:30:00Z"
    assert wed.close_at == "2024-11-27T21:00:00Z"
    assert (thu.is_session, thu.open_at, thu.close_at) == (
        False,
        "2024-11-28T00:00:00Z",
        "2024-11-28T00:00:00Z",
    )
    assert (fri.is_session, fri.early_close) == (True, True)
    assert fri.close_at == "2024-11-29T18:00:00Z"
    assert (sat.is_session, sat.early_close) == (False, False)
    assert {d.calendar_id for d in resp.days} == {"XNYS"}
    datetime.datetime.strptime(resp.generated_at, "%Y-%m-%dT%H:%M:%SZ")


@pytest.mark.parametrize(
    ("calendar", "first", "last"),
    [
        ("XXXX", "2024-11-27", "2024-11-28"),
        ("XNYS", "2024-11-28", "2024-11-27"),
        ("XNYS", "2024-1-1", "2024-11-27"),
        ("XNYS", "nope", "2024-11-27"),
    ],
)
def test_calendar_rpc_bad_request_is_invalid_argument(
    calendar: str, first: str, last: str
) -> None:
    with pytest.raises(grpc.aio.AioRpcError) as caught:
        _call(_request(calendar, first, last))
    assert caught.value.code() == grpc.StatusCode.INVALID_ARGUMENT

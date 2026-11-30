"""IbGateway.resolve over a fake ib."""

from __future__ import annotations

import asyncio
from typing import Any

import pytest
from ib_async import Contract, ContractDetails, RequestError
from kit.fakeclock import FakeClock
from test_ibgateway import _found, _spec, details_of, make, opened, spin

from optdesk.ibkr.spec import AmbiguousResolve, BrokerError


def test_resolve_found_not_listed() -> None:
    async def run() -> tuple[Any, Any, Any]:
        clock = FakeClock()
        gateway, fake = await opened(clock)
        fake.details = lambda contract: _found(756733)
        found = await gateway.resolve(**_spec())

        async def listed_never(contract: Contract) -> list[ContractDetails]:
            raise RequestError(1, 200, "No security definition")

        fake.details = listed_never
        missing = await gateway.resolve(**_spec())
        fake.details = fake._none
        empty = await gateway.resolve(**_spec())
        return found, missing, empty

    found, missing, empty = asyncio.run(run())
    assert found.found and found.con_id == 756733 and found.exchange == "SMART"
    assert not missing.found and missing.con_id == 0 and missing.error_code == 200
    assert not empty.found and empty.error_code == 0


def test_resolve_other_broker_error_is_raised() -> None:
    async def run() -> None:
        gateway, fake = await opened(FakeClock())

        async def failing(contract: Contract) -> list[ContractDetails]:
            raise RequestError(1, 162, "pacing")

        fake.details = failing
        await gateway.resolve(**_spec())

    with pytest.raises(BrokerError):
        asyncio.run(run())


def test_resolve_several_results_is_error() -> None:
    async def run() -> None:
        gateway, fake = await opened(FakeClock())

        async def two(contract: Contract) -> list[ContractDetails]:
            return [details_of(1), details_of(2)]

        fake.details = two
        await gateway.resolve(**_spec())

    with pytest.raises(AmbiguousResolve):
        asyncio.run(run())


def test_resolve_timeout_is_error_not_negative() -> None:
    async def run() -> str:
        clock = FakeClock()
        gateway, fake = await opened(clock)

        async def never(contract: Contract) -> list[ContractDetails]:
            await asyncio.Event().wait()
            return []

        fake.details = never
        task = asyncio.ensure_future(gateway.resolve(**_spec()))
        await spin()
        await clock.advance(20)
        try:
            await task
        except TimeoutError:
            return "timeout"
        return "returned"

    assert asyncio.run(run()) == "timeout"


def test_resolve_goes_through_lane() -> None:
    async def run() -> tuple[int, int]:
        clock = FakeClock()
        gateway, fake = await opened(clock)
        running = 0
        peak = 0
        release = asyncio.Event()

        async def slow(contract: Contract) -> list[ContractDetails]:
            nonlocal running, peak
            running += 1
            peak = max(peak, running)
            await release.wait()
            running -= 1
            return [details_of(1)]

        fake.details = slow
        tasks = [asyncio.ensure_future(gateway.resolve(**_spec())) for _ in range(6)]
        await spin()
        at_once = running
        release.set()
        await asyncio.gather(*tasks)
        return at_once, peak

    assert asyncio.run(run()) == (2, 2)


def test_resolve_while_disconnected_is_connection_error() -> None:
    async def run() -> None:
        gateway, _ = make(FakeClock())
        await gateway.resolve(**_spec())

    with pytest.raises(ConnectionError):
        asyncio.run(run())


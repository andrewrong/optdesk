"""A history hang: the API says connected, history requests sent to the gateway time out.

A real ProbedGateway over a fake ib, supervised and watched on a FakeClock.
"""

from __future__ import annotations

import asyncio
import json
import logging
from collections.abc import Awaitable, Callable
from typing import Any

import pytest
from kit.fakeclock import FakeClock
from test_ibgateway import FakeIb, probe_passes

from optdesk.ibkr.api import HistoryKey, HistoryRequest, HistoryUnavailable
from optdesk.ibkr.health import render
from optdesk.ibkr.server import supervise
from optdesk.ibkr.session_probe import ProbedGateway, watch_for

IN_USE_CODE = 326


class World:
    """The gateway side: which client ids answer history, which are taken."""

    def __init__(
        self, good: set[int], taken: set[int] | None = None, delay: float = 0.0
    ) -> None:
        self.delay = delay  # seconds a connect takes
        self.good = good
        self.taken = taken or set()
        self.connects: list[int] = []
        self.history_sent: list[int] = []


class WorldIb(FakeIb):
    def __init__(self, clock: FakeClock, world: World) -> None:
        super().__init__(clock)
        self.world = world
        self.client_id = 0

        async def connect(host: str, port: int, client_id: int) -> None:
            world.connects.append(client_id)
            if world.delay:
                await clock.sleep(world.delay)
            self.client_id = client_id
            if client_id in world.taken:
                self.errorEvent.emit(-1, IN_USE_CODE, "client id is in use", None)

        self.client.connectAsync = connect  # type: ignore[method-assign]

    async def reqCurrentTimeAsync(self) -> object:
        return object()

    def reqHistoricalDataAsync(self, *args: Any) -> Awaitable[list[object]]:
        self.world.history_sent.append(self.client_id)
        good = self.client_id in self.world.good

        async def answer() -> list[object]:
            if not good:
                await asyncio.Event().wait()
            return []

        return answer()


def request(day: int) -> HistoryRequest:
    key = HistoryKey("SPY", "STK", "SMART", "USD", 756733)
    return HistoryRequest(key, "trades", day, "")


def build(clock: FakeClock, world: World, **options: Any) -> ProbedGateway:
    return ProbedGateway(
        lambda client: None,
        host="h",
        port=1,
        client_id=33,
        clock=clock,
        ib_factory=lambda: WorldIb(clock, world),
        readonly_probe=probe_passes,
        name="main",
        **options,
    )


async def run_watched(
    clock: FakeClock,
    gateway: ProbedGateway,
    script: Callable[[], Awaitable[None]],
) -> None:
    task = asyncio.ensure_future(
        supervise(gateway, clock, "main", watch_for(gateway, clock, history=True))
    )
    try:
        await clock.advance(10)  # the first session is open
        await script()
    finally:
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)


async def time_out(clock: FakeClock, gateway: ProbedGateway, day: int) -> None:
    """Send one history request that the gateway never answers and let it time out."""
    task = asyncio.ensure_future(gateway.bars(request(day)))
    await clock.advance(60)
    try:
        await task
    except HistoryUnavailable:
        return


def test_history_hang_recovers_with_new_client_id() -> None:
    # covers: A1
    async def run() -> None:
        clock = FakeClock()
        world = World(good={133})
        gateway = build(clock, world)

        async def script() -> None:
            for day in (1, 2, 3):
                await time_out(clock, gateway, day)
            await clock.advance(60)
            assert world.connects == [33, 133]
            state = await gateway.status()
            assert state.connected and state.state == "up"
            assert [(f.name, f.up) for f in state.farms] == [("ushmds", True)]
            assert (await gateway.bars(request(4))) == []
            assert world.connects == [33, 133]  # the new id is kept

        await run_watched(clock, gateway, script)

    asyncio.run(run())


async def hang_then(clock: FakeClock, gateway: ProbedGateway, wait: float) -> float:
    """Time out three requests; return the time of the first timeout."""
    first = 0.0
    for day in (1, 2, 3):
        await time_out(clock, gateway, day)
        first = first or clock.monotonic() - 40
    await clock.advance(wait)
    return first


def test_history_hang_gives_up_after_one_round() -> None:
    # covers: A2
    async def run() -> None:
        clock = FakeClock()
        world = World(
            good=set(), taken={133}
        )  # 326 on the first, silence on the second
        gateway = build(clock, world)

        async def script() -> None:
            first = await hang_then(clock, gateway, 100)
            assert world.connects == [33, 133, 233]
            assert (await gateway.status()).state == "farm_broken"
            assert clock.monotonic() - first < 15 * 60
            await clock.advance(
                30 * 60
            )  # it keeps probing, it does not reconnect again
            assert world.connects == [33, 133, 233]
            assert (await gateway.status()).state == "farm_broken"
            assert len(world.history_sent) > 5

        await run_watched(clock, gateway, script)

    asyncio.run(run())


def test_history_hang_gives_up_after_one_round_without_the_ids_of_other_entries() -> (
    None
):
    # covers: A2
    async def run() -> None:
        clock = FakeClock()
        world = World(good=set())
        gateway = build(clock, world, avoid_ids=frozenset({133}))

        async def script() -> None:
            await hang_then(clock, gateway, 100)
            assert world.connects == [33, 233]
            assert 0 not in world.connects

        await run_watched(clock, gateway, script)

    asyncio.run(run())


def test_history_hang_logs_and_health(caplog: pytest.LogCaptureFixture) -> None:
    # covers: A3
    async def run() -> None:
        clock = FakeClock()
        world = World(good={233}, taken={133}, delay=5)
        gateway = build(clock, world)

        async def script() -> None:
            await time_out(clock, gateway, 1)
            await time_out(clock, gateway, 2)
            assert gateway.history_ok
            third = asyncio.ensure_future(gateway.bars(request(3)))
            await clock.advance(51)  # the history lane waits 50 s
            await clock.advance(1)
            assert not gateway.history_ok  # from detection ...
            with pytest.raises(HistoryUnavailable):
                await third
            up = (await gateway.status()).connected
            code, body = render({"main": up}, ["main"], {"main": gateway.history_ok})
            assert code == 200
            assert json.loads(body) == {
                "gateways": {"main": True},
                "history": {"main": False},
            }
            await clock.advance(100)
            assert gateway.history_ok  # ... until a history request succeeds

        await run_watched(clock, gateway, script)

    with caplog.at_level(logging.INFO, logger="optdesk.ibkr.history_hang"):
        asyncio.run(run())
    lines = [r.getMessage() for r in caplog.records]

    def has(*words: str) -> bool:
        return any(all(w in line for w in words) for line in lines)

    assert has("history_hang gateway=main", "step=detected", "client_id=33")
    assert has("step=disconnect", "client_id=33", "duration_ms=")
    assert has("step=connect", "client_id=133", "outcome=326", "duration_ms=")
    assert has("step=connect", "client_id=233", "outcome=ok", "duration_ms=")
    assert has("step=probe", "client_id=233", "outcome=ok", "duration_ms=")
    assert has("step=recovered", "client_id=233")

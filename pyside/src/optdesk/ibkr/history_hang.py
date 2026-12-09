"""A history hang: history requests sent to the gateway time out while the API stays connected.

HANG_TIMEOUTS timeouts in a row of requests that were really sent (real or probe;
a request that never left, queued or refused by a lane, is not counted, and any
answer resets the count) start one recovery round per incident: disconnect,
reconnect with the configured client id plus 100, then plus 200, and send the
probe after each. A probe that answers keeps that id and reports the history
farm up; if all fail the farm is reported broken and only the probe goes on.
Every step is one log line with the client id, the outcome and the duration, so
the log shows whether another client id helped. All waits go through the Clock.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Awaitable, Iterable
from typing import Protocol

from optdesk.ibkr.farm_probe import FARM_NAME
from optdesk.ibkr.farms import Farms
from optdesk.ibkr.gateways import GatewaySpec
from optdesk.ibkr.health_constants import (
    CLIENT_ID_STEP_S,
    CONNECT_WAIT_S,
    HANG_TIMEOUTS,
    PROBE_WAIT_S,
)
from optdesk.ibkr.timing import Clock, with_timeout

_LOG = logging.getLogger("optdesk.ibkr.history_hang")


def alternative_ids(configured: int, avoid: Iterable[int]) -> tuple[int, ...]:
    """Return the client ids the recovery tries: configured plus 100 and plus 200, never 0 or an avoided one."""
    skip = set(avoid) | {0, configured}
    return tuple(
        i for i in (configured + step for step in CLIENT_ID_STEP_S) if i not in skip
    )


def ids_of_others(mine: GatewaySpec, specs: Iterable[GatewaySpec]) -> frozenset[int]:
    """Return the ids, and their alternatives, of the other entries on the same host and port."""
    taken: set[int] = set()
    for other in specs:
        if other is mine or (other.host, other.port) != (mine.host, mine.port):
            continue
        taken.add(other.client_id)
        taken.update(alternative_ids(other.client_id, ()))
    return frozenset(taken)


class Reconnecting(Protocol):
    """What the recovery round needs of a gateway."""

    client_id: int
    alternatives: tuple[int, ...]

    def drop_session(self) -> None: ...

    async def open_with(self, client_id: int) -> None: ...

    async def probe_bars(self) -> object: ...

    def keep(self, client_id: int) -> None: ...

    def give_up(self) -> None: ...


class HistoryHang:
    """The count of sent timeouts of one gateway and the recovery round it starts."""

    def __init__(self, clock: Clock, name: str, farms: Farms) -> None:
        self._clock = clock
        self._name = name
        self._farms = farms
        self.count = 0
        self.first_at = 0.0
        self.unavailable = False
        self.broken = False
        self.recovering = False
        self._incident = False
        self.tripped = asyncio.Event()

    def timeout(self) -> None:
        """One request that was sent timed out."""
        if self.count == 0:
            self.first_at = self._clock.monotonic()
        self.count += 1
        if self.count >= HANG_TIMEOUTS and not self._incident:
            self._incident = self.unavailable = True
            self.tripped.set()

    def success(self) -> bool:
        """A history request answered; True when that ends an unavailable period."""
        self.count = 0
        ended = self.unavailable
        self.unavailable = self.broken = self._incident = False
        if ended:
            self._farms.probe_ok(FARM_NAME)
        return ended

    def _log(self, step: str, client_id: int, outcome: str, since: float) -> None:
        ms = int((self._clock.monotonic() - since) * 1000)
        _LOG.info(
            "history_hang gateway=%s step=%s client_id=%d outcome=%s duration_ms=%d",
            self._name,
            step,
            client_id,
            outcome,
            ms,
        )

    async def _step[T](
        self, step: str, client_id: int, work: Awaitable[T], wait: float
    ) -> str:
        began = self._clock.monotonic()
        try:
            await with_timeout(self._clock, work, wait)
        except TimeoutError:
            outcome = "timeout"
        except ConnectionError as exc:
            outcome = "326" if type(exc).__name__ == "ClientIdInUse" else "refused"
        except Exception as exc:  # noqa: BLE001 - any failure of a step is an outcome
            outcome = f"error_{type(exc).__name__}"
        else:
            outcome = "ok"
        self._log(step, client_id, outcome, began)
        return outcome

    async def recover(self, gateway: Reconnecting) -> None:
        """Run the one round of this incident; the gateway reads as connected meanwhile."""
        self.tripped.clear()
        self.recovering = True
        try:
            configured = gateway.client_id
            self._log("detected", configured, f"timeouts_{self.count}", self.first_at)
            for client_id in gateway.alternatives:
                if await self._try(gateway, client_id):
                    return
            self.broken = True
            self._farms.probe_broken(FARM_NAME)
            gateway.give_up()
            self._log("give_up", configured, "farm_broken", self.first_at)
        finally:
            self.recovering = False

    async def _try(self, gateway: Reconnecting, client_id: int) -> bool:
        began = self._clock.monotonic()
        previous = gateway.client_id
        gateway.drop_session()
        self._log("disconnect", previous, "ok", began)
        connected = await self._step(
            "connect", client_id, gateway.open_with(client_id), CONNECT_WAIT_S
        )
        if connected != "ok":
            return False
        if (
            await self._step("probe", client_id, gateway.probe_bars(), PROBE_WAIT_S)
            != "ok"
        ):
            return False
        gateway.keep(client_id)
        self._farms.history_up(FARM_NAME)
        self._log("recovered", client_id, "ok", self.first_at)
        return True

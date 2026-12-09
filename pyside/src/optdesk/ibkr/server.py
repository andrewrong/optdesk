"""Server of the ibkr module: configuration, the sockets, the supervisors and the one loop.

The process serves SessionService, ContractsService, MarketDataService and
AccountService (each by the collect words of its gateway) and
CalendarService, RefBarsService and RefEarningsService (every socket, no gateway needed) over
a Unix socket per gateway under $OT_HOME (and ibkr.sock for the default one),
each gateway an IbGateway with the send guard installed, and answers GET /health
when OT_IBKR_HEALTH_PORT is set. This file holds the one asyncio.run of the package.
"""

from __future__ import annotations

import asyncio
import logging
import os
import signal
import stat
import sys
from collections.abc import Awaitable, Callable, Mapping
from dataclasses import dataclass
from pathlib import Path
from typing import Protocol

import grpc.aio

from optdesk.calendar.rpc import add_calendar_service
from optdesk.ibkr.gateways import (
    COLLECT_WORDS,
    FALLBACK_NAME,
    ConfigError,
    GatewaySpec,
    from_env,
    load_gateways,
    positive_int,
)
from optdesk.ibkr.health import PROBE_DEADLINE_S, HealthServer, Probe, start_health
from optdesk.ibkr.history_hang import ids_of_others
from optdesk.ibkr.model import Gateway, SessionState
from optdesk.ibkr.session_probe import ProbedGateway, StateLog, watch_for
from optdesk.ibkr.timing import Clock, SystemClock
from optdesk.ibkr.transport import (
    build_server,
    configure_logging,
    install_guard,
    log_event,
)
from optdesk.refbars.rpc import add_refbars_service
from optdesk.refearn.rpc import add_refearn_service
from optdesk.yfcache import init_tz_cache

_LOG = logging.getLogger("optdesk.ibkr.server")

BACKOFF_FIRST_S = 1.0
BACKOFF_CAP_S = 60.0
STABLE_SESSION_S = 60.0
POLL_S = 1.0
RESTORE_WAIT_S = 300.0  # a soft loss waits this long for the 1101 or 1102


@dataclass(frozen=True)
class Config:
    """Settings of the process: the gateways and the keys that apply to all of them."""

    home: Path
    gateways: tuple[GatewaySpec, ...]
    default: str
    lines: int
    snapshots: int
    health_port: int | None = None
    named_sockets: bool = True


def load_config(env: Mapping[str, str]) -> Config:
    """Read the settings from env; a missing or bad variable raises ConfigError."""
    home = env.get("OT_HOME", "")
    if not home:
        raise ConfigError("OT_HOME is required")
    file = env.get("OT_IBKR_GATEWAYS")
    if file:
        gateways, default = load_gateways(file)
    else:
        gateways, default = from_env(env), FALLBACK_NAME
    health = env.get("OT_IBKR_HEALTH_PORT")
    return Config(
        home=Path(home),
        gateways=gateways,
        default=default,
        lines=positive_int(env, "OT_IBKR_LINES", 70),
        snapshots=positive_int(env, "OT_IBKR_SNAPSHOTS", 70),
        health_port=positive_int(env, "OT_IBKR_HEALTH_PORT", None) if health else None,
        named_sockets=bool(file),
    )


def socket_path(home: Path, name: str | None = None) -> Path:
    """Return the socket path under home: ibkr.sock, or ibkr-<name>.sock."""
    return home / "run" / ("ibkr.sock" if name is None else f"ibkr-{name}.sock")


def prepare_socket(home: Path, name: str | None = None) -> Path:
    """Create the run directory (mode 0700), remove a stale socket, return the path.

    Any other kind of file at the path is an error.
    """
    path = socket_path(home, name)
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    path.parent.chmod(0o700)
    try:
        mode = path.lstat().st_mode
    except FileNotFoundError:
        return path
    if not stat.S_ISSOCK(mode):
        raise ConfigError("a file that is not a socket is at the socket path")
    path.unlink()
    return path


def next_delay(delay: float) -> float:
    """Return the backoff after delay: doubled, capped."""
    return min(delay * 2, BACKOFF_CAP_S)


class Supervised(Protocol):
    """The two calls the supervisor makes on a gateway."""

    async def open_session(self) -> None: ...

    async def status(self) -> SessionState: ...


async def supervise(
    gateway: Supervised,
    clock: Clock,
    name: str,
    watch: Callable[[], Awaitable[None]] | None = None,
) -> None:
    """Keep the session open: connect, poll, and reconnect with a capped backoff.

    A session that was never connected nor soft_lost, or that ends within
    STABLE_SESSION_S, keeps the backoff growing; only a longer one sends it back to
    BACKOFF_FIRST_S. A soft loss (a 1100, the socket still up) keeps the session
    for RESTORE_WAIT_S, so a 1101 or 1102 restores it; the wait counts as session time.
    watch (the probes of session_probe) runs for the life of each session.
    One log line per state change (StateLog), none per attempt.

    Runs until cancelled.
    """
    delay = BACKOFF_FIRST_S
    log = StateLog(_LOG, name)
    while True:
        try:
            await gateway.open_session()
        except Exception as exc:  # noqa: BLE001 - any connect failure means retry
            log.failed(exc)
            await clock.sleep(delay)
            delay = next_delay(delay)
            continue
        state = await gateway.status()
        log.up(state.generation)
        started = clock.monotonic()
        healthy = state.connected or state.soft_lost
        soft_since: float | None = None
        watched = asyncio.ensure_future(watch()) if watch is not None else None
        try:
            while healthy:
                current = await gateway.status()
                at = clock.monotonic()
                if current.connected:
                    log.restore()
                    soft_since = None
                elif current.soft_lost:
                    log.soft_loss()
                    soft_since = at if soft_since is None else soft_since
                    if at - soft_since >= RESTORE_WAIT_S:
                        break
                else:
                    break
                await clock.sleep(POLL_S)
        finally:
            if watched is not None:
                watched.cancel()
                await asyncio.gather(watched, return_exceptions=True)
        log.down()
        if healthy and clock.monotonic() - started >= STABLE_SESSION_S:
            delay = BACKOFF_FIRST_S
        await clock.sleep(delay)
        delay = next_delay(delay)


GatewayFactory = Callable[[GatewaySpec], Gateway]


def gateway_factory(
    config: Config, clock: Clock, build: Callable[..., Gateway] = ProbedGateway
) -> GatewayFactory:
    """Return the factory that builds a guarded gateway for a spec."""

    def make(spec: GatewaySpec) -> Gateway:
        return build(
            install_guard,
            host=spec.host,
            port=spec.port,
            client_id=spec.client_id,
            market_data_type=spec.market_data_type,
            lines=config.lines,
            snapshots=config.snapshots,
            clock=clock,
            name=spec.name,
            avoid_ids=ids_of_others(spec, config.gateways),
        )

    return make


def _probe(gateway: Supervised, loop: asyncio.AbstractEventLoop) -> Probe:
    def probe() -> bool:
        future = asyncio.run_coroutine_threadsafe(gateway.status(), loop)
        try:
            return future.result(PROBE_DEADLINE_S).connected
        except BaseException:
            future.cancel()
            raise

    return probe


def _socket_paths(config: Config, spec: GatewaySpec) -> list[Path]:
    """Prepare the sockets of spec: its own by name, and ibkr.sock for the default."""
    if not set(spec.collect) & set(COLLECT_WORDS):
        return []
    paths = []
    if config.named_sockets:
        paths.append(prepare_socket(config.home, spec.name))
    if spec.name == config.default and "market_data" in spec.collect:
        paths.append(prepare_socket(config.home))
    return paths


async def serve(
    config: Config,
    clock: Clock | None = None,
    *,
    make_gateway: GatewayFactory | None = None,
    stop: asyncio.Event | None = None,
    on_ready: Callable[[int | None], None] | None = None,
) -> None:
    """Serve the sockets of every gateway until stop is set, or SIGINT or SIGTERM."""
    import yfinance

    init_tz_cache(yfinance, config.home / "state" / "yf-tz")
    clock = clock or SystemClock()
    factory = make_gateway or gateway_factory(config, clock)
    gateways = {spec.name: factory(spec) for spec in config.gateways}
    plan = [(spec, _socket_paths(config, spec)) for spec in config.gateways]
    servers: list[grpc.aio.Server] = []
    supervisors: list[asyncio.Future[None]] = []
    health: HealthServer | None = None
    started = False
    try:
        for spec, paths in plan:
            if not paths:
                continue
            server = build_server(gateways[spec.name], clock, spec=spec)
            add_calendar_service(server)
            add_refbars_service(server)
            add_refearn_service(server)
            servers.append(server)
            previous = os.umask(0o177)
            try:
                for path in paths:
                    server.add_insecure_port(f"unix:{path}")
            finally:
                os.umask(previous)
        for server in servers:
            await server.start()
        started = True
        for _, paths in plan:
            for path in paths:
                path.chmod(0o600)
        loop = asyncio.get_running_loop()
        if config.health_port is not None:
            probes = {
                spec.name: (spec.required, _probe(gateways[spec.name], loop))
                for spec in config.gateways
            }
            history = {
                name: lambda gateway=gateway: gateway.history_ok
                for name, gateway in gateways.items()
                if name == config.default and hasattr(gateway, "history_ok")
            }
            health = start_health(probes, config.health_port, history=history)
        stopping = stop
        if stopping is None:
            stopping = asyncio.Event()
            for sig in (signal.SIGINT, signal.SIGTERM):
                loop.add_signal_handler(sig, stopping.set)
        supervisors = [
            asyncio.ensure_future(
                supervise(
                    gateways[spec.name],
                    clock,
                    spec.name,
                    watch_for(
                        gateways[spec.name], clock, history=spec.name == config.default
                    ),
                )
            )
            for spec in config.gateways
        ]
        log_event(_LOG, "server_started")
        if on_ready is not None:
            on_ready(None if health is None else health.port)
        await stopping.wait()
    finally:
        for supervisor in supervisors:
            supervisor.cancel()
        await asyncio.gather(*supervisors, return_exceptions=True)
        if health is not None:
            await asyncio.to_thread(health.stop)
        for server in servers:
            await server.stop(grace=1)
        if started:
            log_event(_LOG, "server_stopped")


def main(env: Mapping[str, str]) -> int:
    """Run the service with the settings of env; return the exit status."""
    try:
        config = load_config(env)
    except ConfigError as exc:
        print(f"optdesk.ibkr: {exc}", file=sys.stderr)
        return 2
    configure_logging()
    asyncio.run(serve(config))
    return 0

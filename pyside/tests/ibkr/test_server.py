"""Configuration, the socket and the supervisor of the ibkr server."""

from __future__ import annotations

import asyncio
import json
import logging
import os
import stat
import urllib.error
import urllib.request
from collections.abc import Awaitable, Callable
from pathlib import Path
from typing import Any, cast

import grpc
import pytest
from kit.fakeclock import FakeClock
from kit.sockdir import short_socket_dir

from optdesk.contracts import api as pb
from optdesk.ibkr.gateways import ConfigError, GatewaySpec
from optdesk.ibkr.ibgateway import ClientIdInUse
from optdesk.ibkr.model import AccountRows, AccountValueRow, Gateway, SessionState
from optdesk.ibkr.server import (
    BACKOFF_CAP_S,
    BACKOFF_FIRST_S,
    RESTORE_WAIT_S,
    STABLE_SESSION_S,
    Config,
    gateway_factory,
    load_config,
    main,
    prepare_socket,
    serve,
    socket_path,
    supervise,
)
from optdesk.ibkr.transport import install_guard


def test_socket_path_under_ot_home() -> None:
    config = load_config({"OT_HOME": "/h/x", "OT_IBKR_GATEWAY_PORT": "4002"})
    assert socket_path(config.home) == Path("/h/x/run/ibkr.sock")


def test_socket_modes() -> None:
    import socket

    with short_socket_dir() as home:
        path = prepare_socket(home)
        sock = socket.socket(socket.AF_UNIX)
        previous = os.umask(0o177)
        try:
            sock.bind(str(path))
        finally:
            os.umask(previous)
        path.chmod(0o600)
        try:
            assert stat.S_IMODE(path.parent.stat().st_mode) == 0o700
            assert stat.S_IMODE(path.stat().st_mode) == 0o600
        finally:
            sock.close()


def test_stale_socket_replaced() -> None:
    import socket

    with short_socket_dir() as home:
        path = prepare_socket(home)
        sock = socket.socket(socket.AF_UNIX)
        sock.bind(str(path))
        sock.close()  # the file stays: a stale socket
        assert path.exists()
        assert prepare_socket(home) == path
        assert not path.exists()


def test_regular_file_at_path_is_error(tmp_path: Path) -> None:
    path = socket_path(tmp_path)
    path.parent.mkdir(parents=True)
    path.write_text("not a socket")
    with pytest.raises(ConfigError):
        prepare_socket(tmp_path)
    assert path.read_text() == "not a socket"


def test_missing_variable_names_it() -> None:
    with pytest.raises(ConfigError, match="OT_HOME"):
        load_config({"OT_IBKR_GATEWAY_PORT": "4002"})
    with pytest.raises(ConfigError, match="OT_IBKR_GATEWAY_PORT") as caught:
        load_config({"OT_HOME": "/secret-home"})
    assert "/secret-home" not in str(caught.value)
    with pytest.raises(ConfigError, match="OT_IBKR_GATEWAY_PORT") as bad:
        load_config({"OT_HOME": "/h", "OT_IBKR_GATEWAY_PORT": "abc"})
    assert "abc" not in str(bad.value)


def test_load_config_without_file_is_unchanged() -> None:
    config = load_config({"OT_HOME": "/h", "OT_IBKR_GATEWAY_PORT": "4002"})
    (spec,) = config.gateways
    assert spec.name == "default" == config.default
    assert spec.host == "127.0.0.1" and spec.port == 4002
    assert spec.client_id == 33 and config.lines == 70 and config.snapshots == 70
    assert spec.market_data_type == 2 and spec.required
    assert config.health_port is None and not config.named_sockets


def test_market_data_type_env_override() -> None:
    env = {
        "OT_HOME": "/h",
        "OT_IBKR_GATEWAY_PORT": "4002",
        "OT_IBKR_MARKET_DATA_TYPE": "1",
    }
    (spec,) = load_config(env).gateways
    assert (spec.market_data_type, spec.required) == (1, True)


def gateways_file(tmp_path: Path) -> Path:
    path = tmp_path / "gateways.toml"
    path.write_text(
        '[[gateway]]\nname = "a"\nport = 1\naccount = "x"\n'
        'collect = ["market_data"]\nrequired = true\n'
    )
    return path


def test_load_config_reads_the_file(tmp_path: Path) -> None:
    env = {"OT_HOME": "/h", "OT_IBKR_GATEWAYS": str(gateways_file(tmp_path))}
    config = load_config(env | {"OT_IBKR_HEALTH_PORT": "8123"})
    assert [g.name for g in config.gateways] == ["a"] and config.default == "a"
    assert config.health_port == 8123 and config.named_sockets


def test_bad_health_key_names_only_the_key() -> None:
    for bad in ("0", "text", "-3"):
        env = {"OT_HOME": "/h", "OT_IBKR_GATEWAY_PORT": "1", "OT_IBKR_HEALTH_PORT": bad}
        with pytest.raises(ConfigError, match="OT_IBKR_HEALTH_PORT") as caught:
            load_config(env)
        assert bad not in str(caught.value)


def test_main_exits_2_on_a_bad_gateways_file(tmp_path: Path) -> None:
    path = tmp_path / "gateways.toml"
    path.write_text('default = "a"\n')
    assert main({"OT_HOME": str(tmp_path), "OT_IBKR_GATEWAYS": str(path)}) == 2


class RecordingClock(FakeClock):
    def __init__(self) -> None:
        super().__init__()
        self.asked: list[float] = []

    async def sleep(self, seconds: float) -> None:
        self.asked.append(seconds)
        await super().sleep(seconds)


class FlakyGateway:
    def __init__(self, failures: int) -> None:
        self.failures = failures
        self.generation = 0

    async def open_session(self) -> None:
        if self.failures:
            self.failures -= 1
            raise ConnectionError("down")
        self.generation += 1

    async def status(self) -> SessionState:
        return SessionState(self.generation > 0, self.generation, 1)


def test_supervisor_reconnects_with_backoff() -> None:
    async def run() -> tuple[list[float], int]:
        clock = RecordingClock()
        gateway = FlakyGateway(failures=11)
        task = asyncio.ensure_future(supervise(gateway, clock, "main"))
        for _ in range(14):
            for _ in range(10):
                await asyncio.sleep(0)
            await clock.advance(BACKOFF_CAP_S)
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)
        return clock.asked, gateway.generation

    asked, generation = asyncio.run(run())
    doubling = [BACKOFF_FIRST_S * 2**i for i in range(6)]
    assert asked[:8] == [*doubling, BACKOFF_CAP_S, BACKOFF_CAP_S]
    assert asked[:9] == [1.0, 2.0, 4.0, 8.0, 16.0, 32.0, 60.0, 60.0, 60.0]
    assert max(asked) <= BACKOFF_CAP_S
    assert generation == 1


class InUseGateway:
    """open_session raises ClientIdInUse `busy` times (None: always), then succeeds."""

    def __init__(self, busy: int | None) -> None:
        self.busy = busy
        self.attempts = 0
        self.up = False

    async def open_session(self) -> None:
        self.attempts += 1
        if self.busy is None or self.attempts <= self.busy:
            raise ClientIdInUse(7)
        self.up = True

    async def status(self) -> SessionState:
        return SessionState(self.up, 1 if self.up else 0, 1)


def test_supervisor_retries_a_client_id_in_use() -> None:
    async def run() -> None:
        clock = RecordingClock()
        gateway = InUseGateway(busy=2)
        task = asyncio.ensure_future(supervise(gateway, clock, "main"))
        await clock._settle()
        assert gateway.attempts == 1 and not (await gateway.status()).connected
        await clock.advance(BACKOFF_FIRST_S)
        assert gateway.attempts == 2 and not (await gateway.status()).connected
        await clock.advance(2 * BACKOFF_FIRST_S)
        assert gateway.attempts == 3
        assert (await gateway.status()).connected
        assert not task.done()
        assert clock.asked[:2] == [BACKOFF_FIRST_S, 2 * BACKOFF_FIRST_S]
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)

    asyncio.run(run())


def test_client_id_in_use_does_not_stop_the_other_gateways() -> None:
    async def run() -> None:
        clock = FakeClock()
        busy, free = InUseGateway(busy=None), InUseGateway(busy=0)
        tasks = [
            asyncio.ensure_future(supervise(busy, clock, "busy")),
            asyncio.ensure_future(supervise(free, clock, "free")),
        ]
        await clock.advance(BACKOFF_CAP_S * 3)
        assert busy.attempts > 1 and not (await busy.status()).connected
        assert (await free.status()).connected
        assert not any(t.done() for t in tasks)
        for t in tasks:
            t.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

    asyncio.run(run())


class ScriptedGateway:
    """open_session succeeds; a session lives `lifetimes[n]` seconds of fake time (last repeats)."""

    def __init__(
        self, clock: FakeClock, lifetimes: list[float], fails: int = 0
    ) -> None:
        self.clock = clock
        self.lifetimes = lifetimes
        self.fails = fails
        self.opened_at: list[float] = []
        self.until = 0.0
        self.sessions = 0

    async def open_session(self) -> None:
        self.opened_at.append(self.clock.monotonic())
        if self.fails:
            self.fails -= 1
            raise ConnectionError("down")
        life = self.lifetimes[min(self.sessions, len(self.lifetimes) - 1)]
        self.sessions += 1
        self.until = self.clock.monotonic() + life

    async def status(self) -> SessionState:
        return SessionState(self.clock.monotonic() < self.until, self.sessions, 1)


async def run_supervised(
    gateway: ScriptedGateway, clock: FakeClock, seconds: float
) -> None:
    task = asyncio.ensure_future(supervise(gateway, clock, "main"))
    await clock.advance(seconds)
    task.cancel()
    await asyncio.gather(task, return_exceptions=True)


def test_supervisor_backs_off_when_the_session_is_lost_at_once() -> None:
    clock = RecordingClock()
    gateway = ScriptedGateway(clock, [0.0])
    asyncio.run(run_supervised(gateway, clock, 2000.0))
    assert clock.asked[:8] == [
        1,
        2,
        4,
        8,
        16,
        32,
        BACKOFF_CAP_S,
        BACKOFF_CAP_S,
    ]
    assert BACKOFF_FIRST_S not in clock.asked[1:]
    assert max(clock.asked) <= BACKOFF_CAP_S


def test_supervisor_resets_backoff_after_a_stable_session() -> None:
    def next_open_after(lifetime: float) -> float:
        clock = FakeClock()
        # three failed connects raise the delay to 8; the session opens at 7
        gateway = ScriptedGateway(clock, [lifetime], fails=3)
        asyncio.run(run_supervised(gateway, clock, 200.0))
        return gateway.opened_at[4] - gateway.opened_at[3]

    stable = next_open_after(STABLE_SESSION_S)
    short = next_open_after(STABLE_SESSION_S - 1)
    assert stable == STABLE_SESSION_S + BACKOFF_FIRST_S
    assert short == STABLE_SESSION_S - 1 + 8.0


def test_supervisor_waits_after_a_1100_then_lost_session() -> None:
    clock = RecordingClock()
    # first session lives 5 s then is lost; every later one connects but is not healthy
    gateway = ScriptedGateway(clock, [5.0, 0.0])
    asyncio.run(run_supervised(gateway, clock, 30.0))
    assert gateway.opened_at[:5] == [0.0, 6.0, 8.0, 12.0, 20.0]


class SoftLostGateway:
    """open_session succeeds; the session is soft_lost for `soft_for` s, then connected (or never)."""

    def __init__(self, clock: FakeClock, soft_for: float | None) -> None:
        self.clock = clock
        self.soft_for = soft_for
        self.opened_at: list[float] = []

    async def open_session(self) -> None:
        self.opened_at.append(self.clock.monotonic())

    async def status(self) -> SessionState:
        elapsed = self.clock.monotonic() - self.opened_at[-1]
        soft = self.soft_for is None or elapsed < self.soft_for
        return SessionState(not soft, 1, 1, soft_lost=soft)


def test_supervisor_keeps_a_soft_lost_session_until_the_restore(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level(logging.INFO, logger="optdesk.ibkr.server")
    clock = FakeClock()
    gateway = SoftLostGateway(clock, 45.0)
    asyncio.run(run_supervised(cast(Any, gateway), clock, 200.0))
    assert gateway.opened_at == [0.0]
    assert "session_down" not in caplog.text
    assert "session_up" in caplog.text


def test_supervisor_reconnects_when_the_restore_never_comes() -> None:
    clock = FakeClock()
    gateway = SoftLostGateway(clock, None)
    asyncio.run(run_supervised(cast(Any, gateway), clock, RESTORE_WAIT_S + 10.0))
    assert gateway.opened_at[0] == 0.0
    assert len(gateway.opened_at) == 2
    assert gateway.opened_at[1] == RESTORE_WAIT_S + BACKOFF_FIRST_S


class FakeGateway:
    def __init__(self, fail: bool = False) -> None:
        self.fail = fail
        self.opened = 0
        self.connected = False

    async def open_session(self) -> None:
        self.opened += 1
        if self.fail:
            raise ConnectionError("down")
        self.connected = True

    async def status(self) -> SessionState:
        return SessionState(self.connected, int(self.connected), 1)


def spec(
    name: str,
    port: int,
    *,
    required: bool = True,
    collect: tuple[str, ...] = ("market_data",),
) -> GatewaySpec:
    return GatewaySpec(name=name, port=port, collect=collect, required=required)


def make_config(
    home: Path,
    *specs: GatewaySpec,
    default: str | None = None,
    health_port: int | None = None,
) -> Config:
    return Config(
        home=home,
        gateways=specs,
        default=default or specs[0].name,
        lines=70,
        snapshots=70,
        health_port=health_port,
    )


async def run_serve(
    config: Config,
    fakes: dict[str, FakeGateway],
    check: Callable[[int | None], Awaitable[None]],
) -> None:
    """Start serve over fakes, run check once it is ready, then stop it."""
    stop = asyncio.Event()
    ready: asyncio.Future[int | None] = asyncio.get_running_loop().create_future()
    task = asyncio.ensure_future(
        serve(
            config,
            FakeClock(),
            make_gateway=lambda s: cast(Gateway, fakes[s.name]),
            stop=stop,
            on_ready=ready.set_result,
        )
    )
    try:
        done, _ = await asyncio.wait(
            {task, cast(asyncio.Future[Any], ready)},
            return_when=asyncio.FIRST_COMPLETED,
        )
        if task in done:
            await task
        port = await ready
        for _ in range(20):
            await asyncio.sleep(0)
        await check(port)
    finally:
        stop.set()
        await task


def get_health(port: int) -> tuple[int, dict[str, Any]]:
    try:
        with urllib.request.urlopen(f"http://localhost:{port}/health", timeout=5) as r:
            return r.status, json.loads(r.read())
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read())


def test_serve_sockets_per_name_and_default() -> None:
    async def scenario(home: Path, config: Config, names: set[str]) -> None:
        async def check(_: int | None) -> None:
            run = home / "run"
            assert {p.name for p in run.iterdir()} == names
            assert stat.S_IMODE(run.stat().st_mode) == 0o700
            for p in run.iterdir():
                assert stat.S_ISSOCK(p.lstat().st_mode)
                assert stat.S_IMODE(p.lstat().st_mode) == 0o600

        await run_serve(config, {s.name: FakeGateway() for s in config.gateways}, check)

    import socket

    with short_socket_dir() as home:
        a, b = spec("a", 1), spec("b", 2)
        stale = prepare_socket(home, "a")
        old = socket.socket(socket.AF_UNIX)
        old.bind(str(stale))
        old.close()  # a stale socket file stays
        asyncio.run(
            scenario(
                home,
                make_config(home, a, b, default="b"),
                {"ibkr-a.sock", "ibkr-b.sock", "ibkr.sock"},
            )
        )
    with short_socket_dir() as home:
        asyncio.run(
            scenario(
                home,
                make_config(home, a, b),
                {"ibkr-a.sock", "ibkr-b.sock", "ibkr.sock"},
            )
        )
    with short_socket_dir() as home:
        only = spec("c", 3, collect=("positions",))
        asyncio.run(
            scenario(
                home,
                make_config(home, a, only),
                {"ibkr-a.sock", "ibkr-c.sock", "ibkr.sock"},
            )
        )
    with short_socket_dir() as home:
        path = socket_path(home, "a")
        path.parent.mkdir(parents=True)
        path.write_text("not a socket")
        with pytest.raises(ConfigError):
            asyncio.run(scenario(home, make_config(home, a), set()))
        assert path.read_text() == "not a socket"


def test_one_supervisor_per_entry() -> None:
    fakes = {n: FakeGateway() for n in ("a", "b", "c")}

    async def check(_: int | None) -> None:
        assert all(f.opened == 1 for f in fakes.values())

    with short_socket_dir() as home:
        config = make_config(
            home, spec("a", 1), spec("b", 2, required=False), spec("c", 3)
        )
        asyncio.run(run_serve(config, fakes, check))


def test_not_required_down_does_not_stop_the_others() -> None:
    fakes = {"a": FakeGateway(), "b": FakeGateway(fail=True)}

    async def check(port: int | None) -> None:
        assert port is not None
        status, body = await asyncio.to_thread(get_health, port)
        assert status == 200 and body == {"gateways": {"a": True, "b": False}}

    with short_socket_dir() as home:
        config = make_config(
            home, spec("a", 1), spec("b", 2, required=False), health_port=0
        )
        asyncio.run(run_serve(config, fakes, check))


def test_serve_starts_and_stops_health() -> None:
    fake = FakeGateway()
    seen: list[int] = []

    async def check(port: int | None) -> None:
        assert port is not None
        seen.append(port)
        assert (await asyncio.to_thread(get_health, port))[0] == 200
        fake.connected = False
        fake.fail = True
        assert (await asyncio.to_thread(get_health, port))[0] == 503

    with short_socket_dir() as home:
        asyncio.run(
            run_serve(
                make_config(home, spec("a", 1), health_port=0), {"a": fake}, check
            )
        )
    with pytest.raises(OSError):
        urllib.request.urlopen(f"http://localhost:{seen[0]}/health", timeout=2)


def test_serve_without_health_port_starts_no_listener() -> None:
    async def check(port: int | None) -> None:
        assert port is None

    with short_socket_dir() as home:
        asyncio.run(
            run_serve(make_config(home, spec("a", 1)), {"a": FakeGateway()}, check)
        )


class RecordingClient:
    def __init__(self) -> None:
        self.sent: list[object] = []

    def send(self, *fields: object, **_: Any) -> None:
        self.sent.append(fields)

    def sendMsg(self, msg: str | None) -> None:
        self.sent.append(msg)


def test_every_gateway_gets_the_guard() -> None:
    guards: list[Callable[[Any], None]] = []

    def build(guard: Callable[[Any], None], **_: Any) -> Gateway:
        guards.append(guard)
        return cast(Gateway, FakeGateway())

    with short_socket_dir() as home:
        config = make_config(home, spec("a", 1), spec("b", 2))
    factory = gateway_factory(config, FakeClock(), build)
    for s in config.gateways:
        factory(s)
    assert len(guards) == 2 and all(g is install_guard for g in guards)
    for guard in guards:
        client = RecordingClient()
        guard(client)
        with pytest.raises(Exception):  # noqa: B017 - the guard's refusal type is its own
            client.send(3, 1)  # an order id
        assert client.sent == []


class AccountFake(FakeGateway):
    async def account(self, *, summary: bool, positions: bool) -> AccountRows:
        return AccountRows(1, (AccountValueRow("Cushion", "0.5", "USD"),), ())


def test_account_only_gateway_has_a_socket() -> None:
    home_box: list[Path] = []

    async def check(_: int | None) -> None:
        home = home_box[0]
        assert (home / "run" / "ibkr-b.sock").exists()
        target = f"unix:{socket_path(home, 'b')}"
        async with grpc.aio.insecure_channel(target) as channel:
            reply = await pb.AccountServiceStub(channel).Account(pb.AccountRequest())
            assert reply.generation == 1
            assert [v.tag for v in reply.values] == ["Cushion"]
            with pytest.raises(grpc.aio.AioRpcError) as raised:
                async for item in pb.MarketDataServiceStub(channel).Snapshot(
                    pb.SnapshotRequest()
                ):
                    assert item is None
            assert raised.value.code() == grpc.StatusCode.UNIMPLEMENTED

    with short_socket_dir() as home:
        home_box.append(home)
        both = spec("b", 2, collect=("account_summary", "positions"))
        config = make_config(home, spec("a", 1), both)
        fakes = {"a": FakeGateway(), "b": AccountFake()}
        asyncio.run(run_serve(config, fakes, check))


def test_default_socket_still_needs_market_data() -> None:
    async def check(_: int | None) -> None:
        run = home_box[0] / "run"
        assert {p.name for p in run.iterdir()} == {"ibkr-b.sock"}

    home_box: list[Path] = []
    with short_socket_dir() as home:
        home_box.append(home)
        only = spec("b", 2, collect=("account_summary",))
        asyncio.run(run_serve(make_config(home, only), {"b": AccountFake()}, check))


def test_connection_lines_name_their_gateway(caplog: pytest.LogCaptureFixture) -> None:
    async def run() -> None:
        clock = FakeClock()
        down = FakeGateway(fail=True)
        up = FakeGateway()
        tasks = [
            asyncio.ensure_future(supervise(up, clock, "main")),
            asyncio.ensure_future(supervise(down, clock, "wife")),
        ]
        for _ in range(20):
            await asyncio.sleep(0)
        up.connected = False
        for _ in range(20):
            await clock.advance(30)
            await asyncio.sleep(0)
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)

    with caplog.at_level(logging.INFO, logger="optdesk.ibkr.server"):
        asyncio.run(run())
    lines = [r.getMessage() for r in caplog.records]
    assert any(m.startswith("session_up gateway=main generation=1") for m in lines)
    assert any(m.startswith("session_down gateway=wife") for m in lines)
    assert any(m.startswith("session_down gateway=main") for m in lines)
    assert not any("gateway=wife" in m and m.startswith("connect_ok") for m in lines)


def test_serve_inits_tz_cache(monkeypatch: pytest.MonkeyPatch) -> None:
    # covers: A3
    # serve() sets the yfinance tz cache location first: before any gateway is even built,
    # so nothing it starts can fetch ahead of the cache location.
    events: list[str] = []
    fake = FakeGateway()

    def record(_yf: Any, directory: Path) -> None:
        events.append(f"init {directory.parent.name}/{directory.name}")

    def make(_spec: GatewaySpec) -> Gateway:
        events.append("gateway")
        return cast(Gateway, fake)

    monkeypatch.setattr("optdesk.ibkr.server.init_tz_cache", record)

    async def scenario(config: Config) -> None:
        stop = asyncio.Event()
        ready: asyncio.Future[int | None] = asyncio.get_running_loop().create_future()
        task = asyncio.ensure_future(
            serve(config, FakeClock(), make_gateway=make, stop=stop, on_ready=ready.set_result)
        )
        await ready
        stop.set()
        await task

    with short_socket_dir() as home:
        asyncio.run(scenario(make_config(home, spec("a", 1))))
    assert events == ["init state/yf-tz", "gateway"]

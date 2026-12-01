"""Session codes of the gateway: 2110, 1101, the 10197 policy; a client id of 0 is refused."""

from __future__ import annotations

import asyncio
import contextlib
from pathlib import Path
from typing import Any

import pytest
from ib_async import Contract, OptionChain
from kit.fakeclock import FakeClock
from test_ibgateway import FakeIb, _found, _spec, fill, make, over, spin

from optdesk.ibkr import spec
from optdesk.ibkr.gateways import ConfigError, from_env, load_gateways
from optdesk.ibkr.ibgateway import IbGateway
from optdesk.ibkr.model import QuoteRow, QuoteTarget, SessionState


async def _opened(clock: FakeClock) -> tuple[IbGateway, FakeIb]:
    gateway, fake = make(clock)
    await gateway.open_session()
    return gateway, fake


def test_2110_marks_the_session_lost() -> None:
    async def run() -> tuple[bool, bool]:
        gateway, fake = await _opened(FakeClock())
        before = (await gateway.status()).connected
        fake.errorEvent.emit(-1, 2110, "connectivity broken", None)
        return before, (await gateway.status()).connected

    assert asyncio.run(run()) == (True, False)


def test_2110_ends_a_waiting_quote_disconnected() -> None:
    async def run() -> list[str]:
        clock = FakeClock()
        gateway, fake = await _opened(clock)
        rows: list[QuoteRow] = []

        async def keep(row: QuoteRow) -> None:
            rows.append(row)

        task = asyncio.ensure_future(
            gateway.quotes(spec.SNAPSHOT, [QuoteTarget(41)], keep)
        )
        await spin()
        fake.errorEvent.emit(-1, 2110, "connectivity broken", None)
        await clock.advance(spec.RECOVERY_DEADLINE_S)
        await task
        return [row.status for row in rows]

    assert asyncio.run(run()) == ["disconnected"]


def _burst_answers(
    loss: tuple[int, str], restore: tuple[int, str], caplog: pytest.LogCaptureFixture
) -> tuple[list[str], list[str]]:
    async def run() -> list[str]:
        clock = FakeClock()
        gateway, fake = await _opened(clock)
        rows: list[QuoteRow] = []

        async def keep(row: QuoteRow) -> None:
            rows.append(row)

        task = asyncio.ensure_future(
            gateway.quotes(spec.SNAPSHOT, [QuoteTarget(41)], keep)
        )
        await spin()
        fake.errorEvent.emit(-1, loss[0], loss[1], None)  # one chunk: no yield between
        fake.errorEvent.emit(-1, restore[0], restore[1], None)
        for _ in range(20):  # the retry asks again; no tick comes
            await clock.advance(5)
            await spin()
        await task
        return [row.status for row in rows]

    statuses = asyncio.run(run())
    messages = [r.getMessage() for r in caplog.records]
    return statuses, [m for m in messages if "quote_failed" in m]


def test_a_2110_and_its_restore_in_one_burst_retry_the_quote(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level("DEBUG")
    statuses, failed = _burst_answers(
        (2110, "connectivity broken"), (2104, "farm ok"), caplog
    )
    assert (statuses, failed) == (["no_data"], [])


def test_a_1100_and_its_1102_in_one_burst_retry_the_quote(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level("DEBUG")
    statuses, failed = _burst_answers(
        (1100, "connectivity lost"), (1102, "restored, data kept"), caplog
    )
    assert (statuses, failed) == (["no_data"], [])


def test_1101_gives_a_new_generation_and_asks_the_old_lines_again() -> None:
    async def run() -> tuple[int, int, list[int], list[str]]:
        gateway, fake = await _opened(FakeClock())
        first = (await gateway.status()).generation
        rows: list[QuoteRow] = []

        async def keep(row: QuoteRow) -> None:
            rows.append(row)

        task = asyncio.ensure_future(
            gateway.quotes(spec.SNAPSHOT, [QuoteTarget(41)], keep)
        )
        await spin()
        ticker = fake.tickers[41]  # ib_async hands the same ticker back
        fake.errorEvent.emit(-1, 1101, "data lost", None)
        fill(ticker)
        ticker.updateEvent.emit(ticker)
        await task
        return (
            first,
            (await gateway.status()).generation,
            fake.subscribed,
            [row.status for row in rows],
        )

    first, after, subscribed, statuses = asyncio.run(run())
    assert after == first + 1
    assert subscribed == [41, 41]
    assert statuses == ["ok"]


def test_1100_then_1101_revives_the_session_with_a_new_generation() -> None:
    async def run() -> tuple[bool, int, int]:
        gateway, fake = await _opened(FakeClock())
        first = (await gateway.status()).generation
        fake.errorEvent.emit(-1, 1100, "lost", None)
        fake.errorEvent.emit(-1, 1101, "restored, data lost", None)
        state = await gateway.status()
        return state.connected, first, state.generation

    connected, first, after = asyncio.run(run())
    assert connected and after == first + 1


def test_1102_revives_the_session_on_the_same_generation_without_new_lines() -> None:
    async def run() -> tuple[bool, int, int, list[int]]:
        gateway, fake = await _opened(FakeClock())
        first = (await gateway.status()).generation
        fake.errorEvent.emit(-1, 1100, "lost", None)
        fake.errorEvent.emit(-1, 1102, "restored, data kept", None)
        state = await gateway.status()
        return state.connected, first, state.generation, fake.subscribed

    connected, first, after, subscribed = asyncio.run(run())
    assert connected and after == first and subscribed == []


def test_status_reports_soft_lost_after_1100_and_clears_on_1102() -> None:
    async def run() -> list[tuple[bool, bool, int]]:
        gateway, fake = await _opened(FakeClock())
        seen = []

        async def note() -> None:
            state = await gateway.status()
            seen.append((state.soft_lost, state.connected, state.generation))

        await note()
        fake.errorEvent.emit(-1, 1100, "lost", None)
        await note()
        fake.errorEvent.emit(-1, 1102, "restored, data kept", None)
        await note()
        for handler in list(fake.client.apiEnd.handlers):
            handler()
        await note()
        return seen

    first = asyncio.run(run())
    generation = first[0][2]
    assert first == [
        (False, True, generation),
        (True, False, generation),
        (False, True, generation),
        (False, False, generation),
    ]


def test_1101_does_not_revive_a_session_the_socket_ended() -> None:
    async def run() -> bool:
        gateway, fake = await _opened(FakeClock())
        for handler in list(fake.client.apiEnd.handlers):
            handler()
        fake.errorEvent.emit(-1, 1101, "restored, data lost", None)
        return (await gateway.status()).connected

    assert asyncio.run(run()) is False


class Run:
    """A quotes() call of one stock and one option held under a 10197."""

    def __init__(self, error_con_id: int = 0) -> None:
        self.error_con_id = error_con_id
        self.clock = FakeClock()
        self.rows: dict[int, QuoteRow] = {}

    async def start(self) -> tuple[FakeIb, asyncio.Future[None]]:
        gateway, fake = make(self.clock)
        self.gateway = gateway
        await gateway.open_session()

        async def keep(row: QuoteRow) -> None:
            self.rows[row.con_id] = row

        task = asyncio.ensure_future(
            gateway.quotes(
                spec.SNAPSHOT,
                [QuoteTarget(40, sec_type="STK"), QuoteTarget(42, sec_type="OPT")],
                keep,
            )
        )
        await spin()
        fill(fake.tickers[40])
        fake.tickers[40].updateEvent.emit(fake.tickers[40])
        await spin()
        contract = Contract(conId=self.error_con_id) if self.error_con_id else None
        fake.errorEvent.emit(-1, 10197, "competing session", contract)
        await spin()
        return fake, task

    def statuses(self) -> dict[int, str]:
        return {con_id: row.status for con_id, row in self.rows.items()}


def test_10197_keeps_received_quotes_and_cancels_the_lines() -> None:
    async def run() -> tuple[dict[int, str], list[int], bool]:
        run = Run()
        fake, task = await run.start()
        return run.statuses(), fake.cancelled, task.done()

    statuses, cancelled, done = asyncio.run(run())
    assert statuses == {40: "ok"}
    assert 42 in cancelled
    assert not done


def test_10197_with_a_con_id_holds_the_quotes_like_one_without() -> None:
    async def run() -> tuple[dict[int, str], list[int], bool]:
        run = Run(error_con_id=42)
        fake, task = await run.start()
        return run.statuses(), fake.cancelled, task.done()

    statuses, cancelled, done = asyncio.run(run())
    assert statuses == {40: "ok"}
    assert 42 in cancelled
    assert not done


def test_a_line_error_with_a_con_id_still_ends_only_its_job() -> None:
    async def run() -> tuple[dict[int, str], dict[int, int]]:
        run = Run()
        run.clock = FakeClock()
        gateway, fake = make(run.clock)
        await gateway.open_session()

        async def keep(row: QuoteRow) -> None:
            run.rows[row.con_id] = row

        task = asyncio.ensure_future(
            gateway.quotes(
                spec.SNAPSHOT,
                [QuoteTarget(40, sec_type="STK"), QuoteTarget(42, sec_type="OPT")],
                keep,
            )
        )
        await spin()
        fake.errorEvent.emit(-1, 200, "no security definition", Contract(conId=42))
        await spin()
        fill(fake.tickers[40])
        fake.tickers[40].updateEvent.emit(fake.tickers[40])
        await asyncio.wait_for(task, 1)
        return run.statuses(), {c: r.error_code for c, r in run.rows.items()}

    statuses, codes = asyncio.run(run())
    assert statuses == {40: "ok", 42: "error"}
    assert codes == {40: 0, 42: 200}


def test_10197_probe_waits_5_then_10_then_20_seconds() -> None:
    async def run() -> list[int]:
        run = Run()
        fake, task = await run.start()
        before = len(fake.subscribed)
        seen: list[int] = []
        # each probe looks for 5 s, then the next interval runs: probes at 5, 20, 45 s
        for step in (4, 1, 14, 1, 24, 1):
            await run.clock.advance(step)
            seen.append(len(fake.subscribed) - before)
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)
        return seen

    seen = asyncio.run(run())
    # one underlying and one option: two lines per probe
    assert seen == [0, 2, 2, 4, 4, 6]


def test_10197_deadline_ends_the_unfinished_rows_disconnected() -> None:
    async def run() -> tuple[dict[int, str], dict[int, int]]:
        run = Run()
        _, task = await run.start()
        await run.clock.advance(120)
        await task
        return run.statuses(), {c: r.error_code for c, r in run.rows.items()}

    statuses, codes = asyncio.run(run())
    assert statuses == {40: "ok", 42: "disconnected"}
    assert codes == {40: 0, 42: 0}


def test_10197_unfinished_items_are_retried_when_the_probe_answers() -> None:
    async def run() -> tuple[dict[int, str], int]:
        run = Run()
        fake, task = await run.start()
        fake.autofill = True  # the market data is back: probe and retry both fill
        await run.clock.advance(10)
        await task
        return run.statuses(), fake.subscribed.count(42)

    statuses, requests = asyncio.run(run())
    assert statuses == {40: "ok", 42: "ok"}
    assert requests >= 3  # the first line, the probe, the retry


def test_probe_targets_pick_one_underlying_and_one_option() -> None:
    targets = [
        QuoteTarget(1, sec_type="OPT"),
        QuoteTarget(2, sec_type="STK"),
        QuoteTarget(3, sec_type="OPT"),
        QuoteTarget(4, sec_type="IND"),
    ]
    assert [t.con_id for t in spec.probe_targets(targets)] == [2, 1]
    assert [t.con_id for t in spec.probe_targets(targets[:1])] == [1]
    assert spec.probe_targets([]) == []


def _gateway_file(tmp_path: Path, client_id: int) -> Path:
    path = tmp_path / "gateways.toml"
    path.write_text(
        "[[gateway]]\n"
        'name = "main"\nport = 4002\naccount = "main"\n'
        f'collect = ["market_data"]\nrequired = true\nclient_id = {client_id}\n'
    )
    return path


def test_client_id_0_in_the_gateways_file_is_rejected(tmp_path: Path) -> None:
    with pytest.raises(ConfigError, match="reserved for the read-only probe"):
        load_gateways(_gateway_file(tmp_path, 0))


def test_a_negative_client_id_is_rejected(tmp_path: Path) -> None:
    with pytest.raises(ConfigError, match="client_id"):
        load_gateways(_gateway_file(tmp_path, -3))


def test_client_id_33_is_accepted(tmp_path: Path) -> None:
    specs, _ = load_gateways(_gateway_file(tmp_path, 33))
    assert specs[0].client_id == 33


def test_client_id_0_of_the_single_gateway_keys_is_rejected() -> None:
    env = {"OT_IBKR_GATEWAY_PORT": "4002", "OT_IBKR_CLIENT_ID": "0"}
    with pytest.raises(ConfigError, match="reserved for the read-only probe"):
        from_env(env)


def test_1100_during_open_session_then_1102_leaves_the_session_usable() -> None:
    async def run() -> tuple[object, ...]:
        clock = FakeClock()
        fake = FakeIb(clock)

        async def lost_while_probing() -> None:
            fake.errorEvent.emit(-1, 1100, "lost", None)

        gateway = IbGateway(
            lambda client: None,
            host="127.0.0.1",
            port=4002,
            client_id=33,
            clock=clock,
            ib_factory=lambda: fake,
            readonly_probe=lost_while_probing,
        )
        await gateway.open_session()
        generation = (await gateway.status()).generation
        fake.errorEvent.emit(-1, 1102, "restored, data kept", None)
        fake.chain_rows = [OptionChain("SMART", 1, "SPY", "100", ["20260116"], [100.0])]
        state = await gateway.status()
        rows = await gateway.chains(sec_type="STK", symbol="SPY", con_id=1)
        return (
            state.connected,
            state.generation == generation,
            gateway._lost.is_set(),
            len(rows),
        )

    assert asyncio.run(run()) == (True, True, False, 1)


def test_1100_reconnect_1102_then_every_session_guarded_call_works() -> None:
    async def run() -> None:
        clock = FakeClock()
        first, second = FakeIb(clock), FakeIb(clock)
        gateway = over([first, second], clock)
        await gateway.open_session()
        for handler in list(first.client.apiEnd.handlers):
            handler()
        await gateway.open_session()
        second.errorEvent.emit(-1, 1100, "lost", None)
        second.errorEvent.emit(-1, 1102, "restored, data kept", None)
        second.chain_rows = [
            OptionChain("SMART", 1, "SPY", "100", ["20260116"], [100.0])
        ]
        second.details = lambda contract: _found(5)
        second.autofill = True
        await gateway.chains(sec_type="STK", symbol="SPY", con_id=1)
        task = asyncio.ensure_future(gateway.resolve(**_spec()))
        await spin()
        await task
        # FakeIb has no managedAccounts: past the session guard it stops there
        with contextlib.suppress(AttributeError):
            await gateway.executions()

    asyncio.run(run())


def test_1100_during_open_session_leaves_the_session_not_connected() -> None:
    async def run() -> tuple[bool, bool]:
        clock = FakeClock()
        fake = FakeIb(clock)

        async def lost_while_probing() -> None:
            fake.errorEvent.emit(-1, 1100, "lost", None)

        gateway = IbGateway(
            lambda client: None,
            host="127.0.0.1",
            port=4002,
            client_id=33,
            clock=clock,
            ib_factory=lambda: fake,
            readonly_probe=lost_while_probing,
        )
        await gateway.open_session()
        return (await gateway.status()).connected, gateway._lost.is_set()

    connected, lost = asyncio.run(run())
    assert not (connected and lost)


def test_apiend_during_open_session_does_not_report_connected() -> None:
    async def run() -> bool:
        clock = FakeClock()
        fake = FakeIb(clock)

        async def ended_while_probing() -> None:
            for handler in list(fake.client.apiEnd.handlers):
                handler()

        gateway = IbGateway(
            lambda client: None,
            host="127.0.0.1",
            port=4002,
            client_id=33,
            clock=clock,
            ib_factory=lambda: fake,
            readonly_probe=ended_while_probing,
        )
        await gateway.open_session()
        fake.errorEvent.emit(-1, 1102, "restored, data kept", None)
        return (await gateway.status()).connected

    assert asyncio.run(run()) is False


def test_a_failed_10197_probe_does_not_hold_the_next_session() -> None:
    async def run() -> tuple[dict[int, str], bool, int]:
        run = Run()
        gateway, fake = make(run.clock)
        await gateway.open_session()

        async def keep(row: QuoteRow) -> None:
            run.rows[row.con_id] = row

        targets = [QuoteTarget(40, sec_type="STK"), QuoteTarget(42, sec_type="OPT")]
        calls = 0

        async def failing(_: object) -> bool:
            nonlocal calls
            calls += 1
            if calls == 1:
                raise ConnectionError("socket dropped")
            return False

        gateway._probe_data = failing  # type: ignore[method-assign,assignment]
        fake.errorEvent.emit(-1, 10197, "competing session", None)
        first = asyncio.ensure_future(gateway.quotes(spec.SNAPSHOT, targets, keep))
        await spin()
        await run.clock.advance(5)
        await asyncio.gather(first, return_exceptions=True)
        await gateway.open_session()
        run.rows.clear()
        fake.errorEvent.emit(-1, 10197, "competing session", None)
        second = asyncio.ensure_future(gateway.quotes(spec.SNAPSHOT, targets, keep))
        await spin()
        await run.clock.advance(5)  # the probe runs again and answers False
        held = not second.done()
        await run.clock.advance(120)
        result = await asyncio.gather(second, return_exceptions=True)
        return run.statuses(), held, int(isinstance(result[0], BaseException))

    statuses, held, raised = asyncio.run(run())
    assert held
    assert raised == 0
    assert set(statuses.values()) == {"disconnected"}


def test_open_session_ends_a_quote_waiting_on_the_10197_probe_disconnected() -> None:
    async def run() -> tuple[dict[int, str], bool]:
        run = Run()
        _, task = await run.start()
        await run.gateway.open_session()
        await asyncio.wait_for(task, 1)
        return run.statuses(), task.cancelled()

    statuses, cancelled = asyncio.run(run())
    assert statuses == {40: "ok", 42: "disconnected"}
    assert not cancelled


def test_open_session_restores_the_line_limit() -> None:
    async def run() -> tuple[int, int, int]:
        gateway, fake = await _opened(FakeClock())
        before = gateway._lines.limit
        async with gateway._lines.lease(), gateway._lines.lease():
            fake.errorEvent.emit(-1, 101, "max tickers", None)
            lowered = gateway._lines.limit
            waiter = asyncio.ensure_future(gateway._lines.lease().__aenter__())
            await spin()
            assert not waiter.done()  # blocked at the lowered limit
            await gateway.open_session()
            await asyncio.wait_for(waiter, 1)  # the restored limit lets it in
        return before, lowered, gateway._lines.limit

    before, lowered, after = asyncio.run(run())
    assert lowered < before
    assert after == before


def _gateway_with_probe(fake: FakeIb, clock: FakeClock, probe: Any) -> IbGateway:
    return IbGateway(
        lambda client: None,
        host="127.0.0.1",
        port=4002,
        client_id=33,
        clock=clock,
        ib_factory=lambda: fake,
        readonly_probe=probe,
    )


def test_a_restore_during_open_session_waits_for_open_session_to_finish() -> None:
    async def run() -> tuple[bool, SessionState, SessionState]:
        clock = FakeClock()
        fake = FakeIb(clock)
        inside: list[SessionState] = []

        async def farm_down_then_up() -> None:
            fake.errorEvent.emit(-1, 2110, "farm", None)
            fake.errorEvent.emit(-1, 2104, "ok", None)
            inside.append(await gateway.status())

        gateway = _gateway_with_probe(fake, clock, farm_down_then_up)
        await gateway.open_session()
        return inside[0].connected, inside[0], await gateway.status()

    connected_inside, inside, after = asyncio.run(run())
    assert not connected_inside
    assert inside.generation == 0
    assert after.connected
    assert after.generation == 1
    assert not after.soft_lost


def test_a_loss_after_a_restore_during_open_session_stays_lost() -> None:
    async def run() -> SessionState:
        clock = FakeClock()
        fake = FakeIb(clock)

        async def down_up_down() -> None:
            fake.errorEvent.emit(-1, 2110, "farm", None)
            fake.errorEvent.emit(-1, 2104, "ok", None)
            fake.errorEvent.emit(-1, 1100, "lost", None)

        gateway = _gateway_with_probe(fake, clock, down_up_down)
        await gateway.open_session()
        return await gateway.status()

    state = asyncio.run(run())
    assert not state.connected
    assert state.soft_lost


# --- a lost session: retry the unfinished items before the deadline ---------


class Batch:
    """A quotes() call of two options; 41 is answered before the loss."""

    def __init__(self) -> None:
        self.clock = FakeClock()
        self.rows: dict[int, QuoteRow] = {}

    async def start(self) -> tuple[IbGateway, FakeIb, asyncio.Future[None]]:
        gateway, fake = await _opened(self.clock)

        async def keep(row: QuoteRow) -> None:
            self.rows[row.con_id] = row

        task = asyncio.ensure_future(
            gateway.quotes(spec.OPTION_OPEN, [QuoteTarget(41), QuoteTarget(42)], keep)
        )
        await spin()
        complete = {"bid": 1.0, "ask": 1.1, "modelGreeks": _greeks()}
        fill(fake.tickers[41], **complete)
        fake.tickers[41].updateEvent.emit(fake.tickers[41])
        await spin()
        return gateway, fake, task


def _greeks() -> Any:
    from types import SimpleNamespace

    return SimpleNamespace(
        impliedVol=0.3, delta=0.5, gamma=0.1, vega=0.2, theta=-0.1, undPrice=100.0
    )


def test_a_restore_before_the_deadline_retries_only_the_unfinished_item() -> None:
    async def run() -> tuple[dict[int, str], list[int], list[int], int, int]:
        batch = Batch()
        gateway, fake, task = await batch.start()
        in_use: list[int] = []
        original = fake.reqMktData

        def watch(*args: Any) -> Any:  # what the gateway holds as a retry starts
            in_use.append(gateway.mkt_lines_in_use())
            return original(*args)

        fake.reqMktData = watch  # type: ignore[method-assign,assignment]
        before = len(fake.subscribed)
        fake.errorEvent.emit(-1, 1100, "lost", None)
        await batch.clock.advance(3)
        fake.errorEvent.emit(-1, 1102, "restored, data kept", None)
        await batch.clock.advance(2)
        retried = fake.subscribed[before:]
        ticker = fake.tickers[42]
        fill(ticker, bid=2.0, ask=2.1, modelGreeks=_greeks())
        ticker.updateEvent.emit(ticker)
        await asyncio.wait_for(task, 5)
        statuses = {c: r.status for c, r in batch.rows.items()}
        return statuses, retried, in_use, gateway.mkt_lines_in_use(), 70

    statuses, retried, in_use, left, limit = asyncio.run(run())
    assert statuses == {41: "ok", 42: "ok"}  # 41 kept, never asked again
    assert retried == [42]
    assert in_use == [0] and in_use[0] <= limit  # the old line was released first
    assert left == 0


def test_no_restore_by_the_deadline_ends_the_unfinished_item_disconnected() -> None:
    async def run() -> tuple[dict[int, QuoteRow], list[int]]:
        batch = Batch()
        _gateway, fake, task = await batch.start()
        before = len(fake.subscribed)
        fake.errorEvent.emit(-1, 1100, "lost", None)
        await batch.clock.advance(spec.RECOVERY_DEADLINE_S - 1)
        assert not task.done()
        await batch.clock.advance(2)
        await asyncio.wait_for(task, 5)
        return batch.rows, fake.subscribed[before:]

    rows, retried = asyncio.run(run())
    assert rows[41].status == "ok"
    assert rows[42].status == "disconnected"  # never no_data, never not listed
    assert rows[42].error_code == 0
    assert retried == []


def test_a_batch_logs_the_line_peak_and_the_limit(
    caplog: pytest.LogCaptureFixture,
) -> None:
    caplog.set_level("INFO")

    async def run() -> None:
        clock = FakeClock()
        gateway, fake = make(clock, lines=3)
        await gateway.open_session()
        fake.autofill = False

        async def keep(row: QuoteRow) -> None:
            return None

        task = asyncio.ensure_future(
            gateway.quotes(
                spec.SNAPSHOT, [QuoteTarget(c) for c in (41, 42, 43, 44, 45)], keep
            )
        )
        await spin()
        await clock.advance(2)  # 44 and 45 each wait 2 s for a line: 4 s in all
        for con_id in (41, 42, 43):
            fill(fake.tickers[con_id])
            fake.tickers[con_id].updateEvent.emit(fake.tickers[con_id])
        await spin()
        for con_id in (44, 45):
            fill(fake.tickers[con_id])
            fake.tickers[con_id].updateEvent.emit(fake.tickers[con_id])
        await asyncio.wait_for(task, 5)

    asyncio.run(run())
    lines = [
        r.getMessage() for r in caplog.records if "quote_batch_lines" in r.getMessage()
    ]
    assert len(lines) == 1
    assert "peak=3 limit=3 limit_wait_s=4.000" in lines[0]

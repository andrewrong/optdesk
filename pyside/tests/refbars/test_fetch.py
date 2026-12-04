"""The yfinance call for one pair, against a fake yfinance object and a fake clock."""

from __future__ import annotations

import datetime
import io
import json
import logging
import sqlite3
from types import SimpleNamespace
from typing import Any
from zoneinfo import ZoneInfo

import peewee
import pytest

from optdesk.refbars.cli import run
from optdesk.refbars.fetch import make_fetcher

NY = ZoneInfo("America/New_York")
COLUMNS = ["Open", "High", "Low", "Close", "Adj Close", "Volume"]


class _Missing(Exception):
    pass


class _Errors:
    class YFRateLimitError(Exception):
        pass

    class YFPricesMissingError(_Missing):
        pass

    class YFTzMissingError(_Missing):
        pass


class _Series:
    def __init__(self, rows: list[tuple[datetime.datetime, float]]) -> None:
        self._rows = rows

    def items(self) -> list[tuple[datetime.datetime, float]]:
        return self._rows


class _Frame:
    """Rows of (stamp, close); `fields` gives other columns by name, one value per row (NaN when absent)."""

    def __init__(
        self,
        rows: list[tuple[datetime.datetime, float]],
        columns: list[str],
        fields: dict[str, list[float]] | None = None,
    ) -> None:
        self._rows = rows
        self.columns = columns
        self._fields = fields or {}
        self.empty = not rows

    def __getitem__(self, name: str) -> _Series:
        if name == "Close":
            return _Series(self._rows)
        values = self._fields.get(name, [float("nan")] * len(self._rows))
        return _Series([(stamp, values[i]) for i, (stamp, _) in enumerate(self._rows)])


class _FakeClock:
    def __init__(self) -> None:
        self.now = 0.0
        self.slept: list[float] = []

    def monotonic(self) -> float:
        return self.now

    def sleep(self, seconds: float) -> None:
        self.slept.append(seconds)
        self.now += seconds


class _FakeYf:
    def __init__(self, outcomes: dict[str, Any]) -> None:
        self.outcomes = outcomes
        self.config = SimpleNamespace(debug=SimpleNamespace(hide_exceptions=True))
        self.exceptions = _Errors
        self.calls: list[tuple[str, dict[str, Any]]] = []
        self.hide_during_call: list[bool] = []
        self.adjusted_outcomes: dict[str, Any] = {}
        self.cache: list[str] = []

    def set_tz_cache_location(self, path: str) -> None:
        self.cache.append(path)

    def Ticker(self, symbol: str) -> Any:
        yf = self

        class _Ticker:
            def history(self, **kwargs: Any) -> Any:
                yf.calls.append((symbol, kwargs))
                yf.hide_during_call.append(yf.config.debug.hide_exceptions)
                outcome = yf.outcomes[symbol]
                if kwargs.get("auto_adjust") and symbol in yf.adjusted_outcomes:
                    outcome = yf.adjusted_outcomes[symbol]
                if isinstance(outcome, Exception):
                    raise outcome
                return outcome

        return _Ticker()


def _day(d: int, hour: int = 0) -> datetime.datetime:
    return datetime.datetime(2026, 11, d, hour, tzinfo=NY)


def _pair(symbol: str = "AAPL", currency: str = "USD") -> Any:
    return {"symbol": symbol, "currency": currency}


def test_auto_adjust_false_and_close_read() -> None:
    frame = _Frame([(_day(16), 189.5), (_day(17), 190.25)], COLUMNS)
    yf = _FakeYf({"AAPL": frame})
    result = make_fetcher(yf)(_pair(), "2026-11-16", "2026-11-17")
    assert yf.calls == [
        (
            "AAPL",
            {
                "start": "2026-11-16",
                "end": "2026-11-18",
                "interval": "1d",
                "auto_adjust": False,
                "actions": False,
                "timeout": 10,
            },
        )
    ]
    assert result["error_code"] == ""
    assert result["bars"] == [
        {
            "session_day": "2026-11-16",
            "open": "",
            "high": "",
            "low": "",
            "close": "189.5000",
            "volume": "",
        },
        {
            "session_day": "2026-11-17",
            "open": "",
            "high": "",
            "low": "",
            "close": "190.2500",
            "volume": "",
        },
    ]


def test_decimal_text_has_no_float_artefact() -> None:
    frame = _Frame([(_day(16), 187.1999969482422), (_day(17), 0.1 + 0.2)], COLUMNS)
    result = make_fetcher(_FakeYf({"AAPL": frame}))(_pair(), "2026-11-16", "2026-11-17")
    assert [b["close"] for b in result["bars"]] == ["187.2000", "0.3000"]


def test_session_day_is_the_exchange_date() -> None:
    late = datetime.datetime(
        2026, 11, 17, 3, tzinfo=datetime.UTC
    )  # 22:00 on the 16th in New York
    frame = _Frame([(late, 10.0)], COLUMNS)
    result = make_fetcher(_FakeYf({"AAPL": frame}))(_pair(), "2026-11-16", "2026-11-17")
    assert result["bars"] == [
        {
            "session_day": "2026-11-16",
            "open": "",
            "high": "",
            "low": "",
            "close": "10.0000",
            "volume": "",
        }
    ]


def test_rate_limit_stops_batch() -> None:
    good = _Frame([(_day(16), 1.0)], COLUMNS)
    yf = _FakeYf({"AAPL": good, "MSFT": _Errors.YFRateLimitError(), "NVDA": good})
    request = {
        "pairs": [_pair("AAPL"), _pair("MSFT"), _pair("NVDA")],
        "from_day": "2026-11-16",
        "to_day": "2026-11-16",
    }
    clock, out = _FakeClock(), io.StringIO()
    code = run(
        ["--deadline", "100"],
        io.StringIO(json.dumps(request)),
        out,
        io.StringIO(),
        clock,
        yf,
    )
    results = json.loads(out.getvalue())["results"]
    assert code == 0
    assert [r["error_code"] for r in results] == ["", "rate_limited", "rate_limited"]
    assert [s for s, _ in yf.calls] == ["AAPL", "MSFT"]


def test_empty_frame_is_no_data_not_empty_bars() -> None:
    yf = _FakeYf(
        {
            "AAPL": _Frame([], COLUMNS),
            "ZZZZ": _Errors.YFPricesMissingError(),
        }
    )
    fetch = make_fetcher(yf)
    for symbol in ("AAPL", "ZZZZ"):
        result = fetch(_pair(symbol), "2026-11-16", "2026-11-17")
        assert result["error_code"] == "no_data"
        assert result["bars"] == []


def test_failures_map_to_codes() -> None:
    class ConnectionError(Exception):
        pass

    class Timeout(Exception):
        pass

    yf = _FakeYf(
        {
            "NET": ConnectionError(),
            "SLOW": Timeout(),
            "BADCOLS": _Frame([(_day(16), 1.0)], ["Close"]),
            "ODD": RuntimeError("x"),
        }
    )
    fetch = make_fetcher(yf)
    codes = {
        s: fetch(_pair(s), "2026-11-16", "2026-11-16")["error_code"]
        for s in yf.outcomes
    }
    assert codes == {
        "NET": "network",
        "SLOW": "timeout",
        "BADCOLS": "source_changed",
        "ODD": "source_changed",
    }


def test_other_currency_is_no_data_without_a_call() -> None:
    yf = _FakeYf({})
    result = make_fetcher(yf)(_pair("SAP", "EUR"), "2026-11-16", "2026-11-17")
    assert result["error_code"] == "no_data"
    assert yf.calls == []


def test_hide_exceptions_restored_after_test() -> None:
    frame = _Frame([(_day(16), 1.0)], COLUMNS)
    yf = _FakeYf({"AAPL": frame, "MSFT": _Errors.YFRateLimitError()})
    fetch = make_fetcher(yf)
    fetch(_pair("AAPL"), "2026-11-16", "2026-11-16")
    fetch(_pair("MSFT"), "2026-11-16", "2026-11-16")
    assert yf.hide_during_call == [False, False]
    assert yf.config.debug.hide_exceptions is True


@pytest.mark.parametrize("value", [float("nan")])
def test_nan_close_is_skipped(value: float) -> None:
    frame = _Frame([(_day(16), value), (_day(17), 2.0)], COLUMNS)
    result = make_fetcher(_FakeYf({"AAPL": frame}))(_pair(), "2026-11-16", "2026-11-17")
    assert result["bars"] == [
        {
            "session_day": "2026-11-17",
            "open": "",
            "high": "",
            "low": "",
            "close": "2.0000",
            "volume": "",
        }
    ]


def test_bar_carries_ohlcv() -> None:
    frame = _Frame(
        [(_day(16), 189.5), (_day(17), 190.25)],
        COLUMNS,
        {
            "Open": [188.00005, 189.1999969482422],
            "High": [190.0, 191.5],
            "Low": [187.25, 188.0],
            "Volume": [1234567.0, 89.0],
        },
    )
    result = make_fetcher(_FakeYf({"AAPL": frame}))(_pair(), "2026-11-16", "2026-11-17")
    assert result["bars"] == [
        {
            "session_day": "2026-11-16",
            "open": "188.0001",
            "high": "190.0000",
            "low": "187.2500",
            "close": "189.5000",
            "volume": "1234567.0000",
        },
        {
            "session_day": "2026-11-17",
            "open": "189.2000",
            "high": "191.5000",
            "low": "188.0000",
            "close": "190.2500",
            "volume": "89.0000",
        },
    ]


def test_nan_open_is_empty_text() -> None:
    nan = float("nan")
    frame = _Frame(
        [(_day(16), 5.0)],
        COLUMNS,
        {"Open": [nan], "High": [nan], "Low": [nan], "Volume": [nan]},
    )
    result = make_fetcher(_FakeYf({"AAPL": frame}))(_pair(), "2026-11-16", "2026-11-16")
    assert result["error_code"] == ""
    assert result["bars"] == [
        {
            "session_day": "2026-11-16",
            "open": "",
            "high": "",
            "low": "",
            "close": "5.0000",
            "volume": "",
        }
    ]


ACTION_COLUMNS = [*COLUMNS, "Dividends", "Stock Splits"]


class TestFetchAdjustedClose:
    def test_adjusted_asks_a_second_call_with_auto_adjust_on(self) -> None:
        raw = _Frame([(_day(16), 189.5), (_day(17), 190.25)], COLUMNS)
        adj = _Frame([(_day(16), 187.1999969482422), (_day(17), 188.0)], COLUMNS)
        yf = _FakeYf({"AAPL": raw})
        yf.adjusted_outcomes["AAPL"] = adj
        result = make_fetcher(yf, adjusted=True)(_pair(), "2026-11-16", "2026-11-17")
        assert [c[1]["auto_adjust"] for c in yf.calls] == [False, True]
        assert result["error_code"] == ""
        assert [(b["close"], b["adj_close"]) for b in result["bars"]] == [
            ("189.5000", "187.2000"),
            ("190.2500", "188.0000"),
        ]

    def test_unset_has_no_adj_close_and_one_raw_call(self) -> None:
        yf = _FakeYf({"AAPL": _Frame([(_day(16), 1.0)], COLUMNS)})
        result = make_fetcher(yf)(_pair(), "2026-11-16", "2026-11-16")
        assert len(yf.calls) == 1
        assert yf.calls[0][1]["auto_adjust"] is False
        assert "adj_close" not in result["bars"][0]

    def test_day_the_adjusted_series_lacks_is_empty(self) -> None:
        raw = _Frame([(_day(16), 5.0), (_day(17), 6.0)], COLUMNS)
        yf = _FakeYf({"AAPL": raw})
        yf.adjusted_outcomes["AAPL"] = _Frame([(_day(17), 4.0)], COLUMNS)
        result = make_fetcher(yf, adjusted=True)(_pair(), "2026-11-16", "2026-11-17")
        assert [b["adj_close"] for b in result["bars"]] == ["", "4.0000"]

    def test_failure_of_the_adjusted_call_keeps_its_code(self) -> None:
        yf = _FakeYf({"AAPL": _Frame([(_day(16), 5.0)], COLUMNS)})
        yf.adjusted_outcomes["AAPL"] = _Errors.YFRateLimitError()
        result = make_fetcher(yf, adjusted=True)(_pair(), "2026-11-16", "2026-11-16")
        assert result["error_code"] == "rate_limited"
        assert yf.calls[1][1]["timeout"] == 10


class TestFetchActions:
    def test_rows_with_a_value_are_returned_and_other_days_are_absent(self) -> None:
        nan = float("nan")
        frame = _Frame(
            [(_day(16), 1.0), (_day(17), 2.0), (_day(18), 3.0)],
            ACTION_COLUMNS,
            {"Dividends": [0.0, 0.24, nan], "Stock Splits": [4.0, 0.0, nan]},
        )
        yf = _FakeYf({"AAPL": frame})
        result = make_fetcher(yf, with_actions=True)(
            _pair(), "2026-11-16", "2026-11-18"
        )
        assert yf.calls[0][1]["actions"] is True
        assert yf.calls[0][1]["auto_adjust"] is False
        assert result["dividends"] == [{"day": "2026-11-17", "value": "0.2400"}]
        assert result["splits"] == [{"day": "2026-11-16", "value": "4.0000"}]

    def test_no_action_gives_empty_lists(self) -> None:
        frame = _Frame(
            [(_day(16), 1.0)],
            ACTION_COLUMNS,
            {"Dividends": [0.0], "Stock Splits": [0.0]},
        )
        result = make_fetcher(_FakeYf({"AAPL": frame}), with_actions=True)(
            _pair(), "2026-11-16", "2026-11-16"
        )
        assert result["dividends"] == []
        assert result["splits"] == []

    def test_unset_has_no_action_keys(self) -> None:
        result = make_fetcher(_FakeYf({"AAPL": _Frame([(_day(16), 1.0)], COLUMNS)}))(
            _pair(), "2026-11-16", "2026-11-16"
        )
        assert "dividends" not in result
        assert "splits" not in result

    def test_error_pair_has_no_action_keys(self) -> None:
        yf = _FakeYf({"AAPL": _Errors.YFRateLimitError()})
        result = make_fetcher(yf, with_actions=True)(
            _pair(), "2026-11-16", "2026-11-16"
        )
        assert result["error_code"] == "rate_limited"
        assert "dividends" not in result


def test_nan_close_is_logged_and_dropped(caplog: pytest.LogCaptureFixture) -> None:
    nan = float("nan")
    ohlv = {name: [1.0, 2.0, 3.0] for name in ("Open", "High", "Low", "Volume")}
    frame = _Frame([(_day(16), 1.0), (_day(17), nan), (_day(18), 3.0)], COLUMNS, ohlv)
    adjusted = _Frame([(_day(16), 1.0), (_day(17), nan), (_day(18), 3.0)], COLUMNS)
    yf = _FakeYf({"AAPL": frame})
    yf.adjusted_outcomes["AAPL"] = adjusted
    with caplog.at_level("WARNING", logger="optdesk.refbars.fetch"):
        result = make_fetcher(yf, adjusted=True)(_pair(), "2026-11-16", "2026-11-18")
    assert [b["session_day"] for b in result["bars"]] == ["2026-11-16", "2026-11-18"]
    messages = [r.getMessage() for r in caplog.records if r.levelname == "WARNING"]
    assert len(messages) == 2
    assert all("AAPL" in m and "2026-11-17" in m for m in messages)


class _NamedOddly(Exception):
    """An exception of no known class whose text names a closed cache database."""


CACHE_FAILURES = [
    sqlite3.OperationalError("database is locked"),
    peewee.OperationalError("unable to open database file"),
    _NamedOddly("Cannot operate on a closed database."),
]


@pytest.mark.parametrize("exc", CACHE_FAILURES, ids=["sqlite3", "peewee", "message"])
def test_operational_error_is_cache_error_and_logged(
    exc: Exception, caplog: pytest.LogCaptureFixture
) -> None:
    # covers: A4
    yf = _FakeYf({"AAPL": exc})
    with caplog.at_level(logging.WARNING):
        result = make_fetcher(yf)(_pair(), "2026-11-16", "2026-11-17")
    assert (result["error_code"], result["bars"]) == ("cache_error", [])
    warnings = [r.getMessage() for r in caplog.records if r.levelno == logging.WARNING]
    assert any(type(exc).__name__ in m and str(exc) in m for m in warnings), warnings


def test_logged_exception_text_is_cut_at_300_chars(
    caplog: pytest.LogCaptureFixture, monkeypatch: pytest.MonkeyPatch
) -> None:
    # The ibkr log scrubber (a process-wide record factory some other test may have installed)
    # blanks records over 200 characters; this test is about the cut of this module alone.
    monkeypatch.setattr(logging, "_logRecordFactory", logging.LogRecord)
    exc = sqlite3.OperationalError("database is locked " + "x" * 1000)
    with caplog.at_level(logging.WARNING):
        result = make_fetcher(_FakeYf({"AAPL": exc}))(
            _pair(), "2026-11-16", "2026-11-17"
        )
    assert result["error_code"] == "cache_error"
    warnings = [r.getMessage() for r in caplog.records if r.levelno == logging.WARNING]
    kept = [m for m in warnings if "OperationalError" in m and "x" * 281 in m]
    assert kept, warnings
    assert all("x" * 282 not in m for m in warnings)


def test_cache_error_is_not_retried_and_cache_not_reset() -> None:
    # covers: A5
    good = _Frame([(_day(16), 1.0)], COLUMNS)
    yf = _FakeYf({"AAPL": sqlite3.OperationalError("database is locked"), "MSFT": good})
    request = {
        "pairs": [_pair("AAPL"), _pair("MSFT")],
        "from_day": "2026-11-16",
        "to_day": "2026-11-16",
    }
    out = io.StringIO()
    code = run(
        ["--deadline", "100"],
        io.StringIO(json.dumps(request)),
        out,
        io.StringIO(),
        _FakeClock(),
        yf,
    )
    results = json.loads(out.getvalue())["results"]
    assert code == 0
    assert [(r["symbol"], r["error_code"]) for r in results] == [
        ("AAPL", "cache_error"),
        ("MSFT", ""),
    ]
    assert [s for s, _ in yf.calls] == ["AAPL", "MSFT"]
    assert yf.cache == []

def _warnings(caplog: pytest.LogCaptureFixture) -> list[str]:
    return [r.getMessage() for r in caplog.records if r.levelname == "WARNING"]


def test_text_or_empty_warns_on_nan_with_field_and_symbol(
    caplog: pytest.LogCaptureFixture,
) -> None:
    # covers: A1
    nan = float("nan")
    frame = _Frame(
        [(_day(16), 5.0), (_day(17), 6.0)],
        COLUMNS,
        {
            "Open": [nan, 6.5],
            "High": [5.5, 7.0],
            "Low": [4.5, 5.5],
            "Volume": [100.0, nan],
        },
    )
    with caplog.at_level("WARNING", logger="optdesk.refbars.fetch"):
        make_fetcher(_FakeYf({"MSFT": frame}))(
            _pair("MSFT"), "2026-11-16", "2026-11-17"
        )
    messages = _warnings(caplog)
    assert len(messages) == 2, messages
    assert all("MSFT" in m for m in messages), messages
    assert sum("open" in m.lower() for m in messages) == 1, messages
    assert sum("volume" in m.lower() for m in messages) == 1, messages


def test_text_or_empty_return_value_unchanged(
    caplog: pytest.LogCaptureFixture,
) -> None:
    # covers: A2, A3
    nan = float("nan")
    frame = _Frame(
        [(_day(16), 189.5), (_day(17), 190.25)],
        COLUMNS,
        {
            "Open": [188.00005, 189.1999969482422],
            "High": [190.0, nan],
            "Low": [187.25, 188.0],
            "Volume": [1234567.0, 89.0],
        },
    )
    with caplog.at_level("WARNING", logger="optdesk.refbars.fetch"):
        result = make_fetcher(_FakeYf({"AAPL": frame}))(
            _pair(), "2026-11-16", "2026-11-17"
        )
    assert result["error_code"] == ""
    assert result["bars"] == [
        {
            "session_day": "2026-11-16",
            "open": "188.0001",
            "high": "190.0000",
            "low": "187.2500",
            "close": "189.5000",
            "volume": "1234567.0000",
        },
        {
            "session_day": "2026-11-17",
            "open": "189.2000",
            "high": "",
            "low": "188.0000",
            "close": "190.2500",
            "volume": "89.0000",
        },
    ]
    # One NaN cell gives exactly one warning; the seven non-NaN cells give none.
    messages = _warnings(caplog)
    assert len(messages) == 1, messages
    assert "high" in messages[0].lower() and "AAPL" in messages[0], messages


def test_fetch_warning_survives_scrubber(caplog: pytest.LogCaptureFixture) -> None:
    # covers: A2
    # Real logger with the production scrubber installed; the warning is longer than 200 chars.
    from optdesk.ibkr.transport import configure_logging

    configure_logging()
    exc = sqlite3.OperationalError("database is locked " + "x" * 1000)
    with caplog.at_level(logging.WARNING):
        make_fetcher(_FakeYf({"AAPL": exc}))(_pair(), "2026-11-16", "2026-11-17")
    warnings = [r.getMessage() for r in caplog.records if r.levelno == logging.WARNING]
    assert any("fetch failed: OperationalError: database is locked" in m for m in warnings), warnings

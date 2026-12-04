"""Entry point of `python -m optdesk.refbars --deadline SECONDS`."""

from __future__ import annotations

import sys
import tempfile
import threading
import time

import yfinance

from optdesk.refbars.cli import run


class _SystemClock:
    def monotonic(self) -> float:
        return time.monotonic()

    def sleep(self, seconds: float) -> None:
        threading.Event().wait(seconds)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="refbars-tz-") as cache_dir:
        yfinance.set_tz_cache_location(cache_dir)
        code = run(sys.argv[1:], sys.stdin, sys.stdout, sys.stderr, _SystemClock(), yfinance)
    sys.exit(code)

"""The yfinance tz cache location, set once per process.

yf.set_tz_cache_location is global: it closes the sqlite connection that concurrent requests
share. A long-running server therefore sets it once at startup, to a fixed directory.
"""

from __future__ import annotations

import threading
from pathlib import Path
from typing import Any

_lock = threading.Lock()
_done = False


def init_tz_cache(yf: Any, directory: Path) -> None:
    """Create directory and point yfinance's tz cache at it; later calls do nothing."""
    global _done
    with _lock:
        if _done:
            return
        directory.mkdir(parents=True, exist_ok=True)
        yf.set_tz_cache_location(str(directory))
        _done = True

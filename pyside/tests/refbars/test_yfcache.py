"""init_tz_cache: the yfinance tz cache location is set once per process and stays usable.

The check runs in a fresh interpreter: "once per process" is process-wide state, so running it
inside the pytest worker would depend on which other tests ran there first.
"""

from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

_SCRIPT = """
import json
import sys
import threading
from pathlib import Path

import yfinance
from yfinance import cache

from optdesk.yfcache import init_tz_cache

first, second = Path(sys.argv[1]), Path(sys.argv[2])
calls = []
real_set = yfinance.set_tz_cache_location


def counting_set(directory):
    calls.append(str(directory))
    real_set(directory)


yfinance.set_tz_cache_location = counting_set

init_tz_cache(yfinance, first)
tz = cache.get_tz_cache()
tz.store("AAPL", "America/New_York")
init_tz_cache(yfinance, first)
init_tz_cache(yfinance, second)
threads = [threading.Thread(target=init_tz_cache, args=(yfinance, second)) for _ in range(8)]
for t in threads:
    t.start()
for t in threads:
    t.join()
tz.store("MSFT", "America/New_York")
print(json.dumps({
    "calls": calls,
    "location": str(cache._TzDBManager.get_location()),
    "aapl": cache.get_tz_cache().lookup("AAPL"),
    "msft": cache.get_tz_cache().lookup("MSFT"),
    "db_file": (first / "tkr-tz.db").is_file(),
}))
"""


def test_init_tz_cache_sets_location_once(tmp_path: Path) -> None:
    # covers: A2
    first = tmp_path / "state" / "yf-tz"
    second = tmp_path / "other"
    done = subprocess.run(
        [sys.executable, "-c", _SCRIPT, str(first), str(second)],
        capture_output=True,
        text=True,
        timeout=120,
        check=False,
    )
    assert done.returncode == 0, done.stderr
    seen = json.loads(done.stdout.strip().splitlines()[-1])
    assert seen["calls"] == [str(first)]
    assert Path(seen["location"]) == first
    assert seen["db_file"] is True
    assert (seen["aapl"], seen["msft"]) == ("America/New_York", "America/New_York")

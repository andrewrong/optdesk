"""A quote whose market time is older than its request is no live price."""

from __future__ import annotations

import logging
from collections.abc import Mapping

_log = logging.getLogger(__name__)
STALE_AFTER_S = 5.0


def drop_stale(
    con_id: int, got: Mapping[str, float], sent: float
) -> Mapping[str, float]:
    """`got`, or nothing when its event_ts is over 5 s before the request `sent`."""
    event_ts = got.get("event_ts")
    if event_ts is None or sent - event_ts <= STALE_AFTER_S:
        return got
    _log.warning("stale_quote con_id=%d behind_s=%.1f", con_id, sent - event_ts)
    return {}

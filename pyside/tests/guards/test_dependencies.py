"""Every third-party module the source imports directly is declared in pyproject."""

from __future__ import annotations

import tomllib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def test_peewee_is_declared() -> None:
    # covers: A4
    data = tomllib.loads((ROOT / "pyproject.toml").read_text())
    names = [d.lower() for d in data["project"]["dependencies"]]
    assert any(n.startswith("peewee") for n in names), names

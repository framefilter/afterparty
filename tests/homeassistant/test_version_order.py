"""Versionen der Update-Entität (ESPHome-API des Lautsprechers) mit dem Vergleich von Home Assistant.

src/afterpartyd/testdata/ha_versions.txt listet Stände aufsteigend: git describe und die gemeldete Form
(esphome_update.go, haVersion). Für jedes geordnete Paar muss Home Assistant "neuer" genau dann sagen, wenn es neuer
ist, mit seinem eigenen Vergleich (update._version_is_newer, AwesomeVersion) und mit dem Abschneiden ab "_", das die
ESPHome-Integration seit 2026.6 davorsetzt (esphome/update.py, version_is_newer). Sonst bietet es kein Update an,
und update.install lehnt ab.
"""

from __future__ import annotations

import itertools
from pathlib import Path

from awesomeversion import AwesomeVersion
from awesomeversion.exceptions import AwesomeVersionCompareException

DATA = Path(__file__).resolve().parents[2] / "src" / "afterpartyd" / "testdata" / "ha_versions.txt"


def _version_is_newer(latest_version: str, installed_version: str) -> bool:
    """Same as homeassistant/components/update/__init__.py; the comparison itself is the AwesomeVersion library."""
    return AwesomeVersion(latest_version) > installed_version


def _versions() -> list[tuple[str, str]]:
    rows = []
    for line in DATA.read_text().splitlines():
        parts = line.split()
        if len(parts) == 2 and not parts[0].startswith("#"):
            rows.append((parts[0], parts[1]))
    return rows


def _newer(latest: str, installed: str, strip: bool) -> bool:
    """Was Home Assistant entscheidet; eine Ausnahme beim Vergleich zählt dort als Update (state "on")."""
    if strip:
        latest, installed = latest.partition("_")[0], installed.partition("_")[0]
    try:
        return _version_is_newer(latest, installed)
    except AwesomeVersionCompareException:
        return True


def _misorders(forms: list[str], strip: bool) -> list[tuple[str, str]]:
    return [
        (forms[i], forms[j])
        for i, j in itertools.permutations(range(len(forms)), 2)
        if _newer(forms[i], forms[j], strip) != (i > j)
    ]


def test_reported_versions_order_in_home_assistant() -> None:
    forms = [ha for _, ha in _versions()]
    assert len(forms) >= 10
    for strip in (False, True):
        assert _misorders(forms, strip) == []


def test_git_describe_alone_does_not_order() -> None:
    """Gegenprobe: die unveränderten Kennungen ordnet Home Assistant nicht (der Fehler, den haVersion behebt)."""
    raw = [describe for describe, _ in _versions()]
    assert _misorders(raw, strip=True)

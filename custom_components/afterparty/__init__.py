"""Afterparty: Harman Kardon Invoke mit eigener Firmware als Home-Assistant-Integration."""

from __future__ import annotations

from homeassistant.const import CONF_API_KEY, CONF_HOST, Platform
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import ConfigEntryError, ConfigEntryNotReady
from homeassistant.helpers import issue_registry as ir
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from .api import AfterpartyClient, AfterpartyError, peer_cert
from .const import CONF_CERT, DOMAIN
from .coordinator import AfterpartyConfigEntry, AfterpartyCoordinator

PLATFORMS: list[Platform] = [
    Platform.BUTTON,
    Platform.MEDIA_PLAYER,
    Platform.SENSOR,
    Platform.SWITCH,
]


def create_client(hass: HomeAssistant, host: str, api_key: str, cert: str = "") -> AfterpartyClient:
    """Client mit gemeinsamer Sitzung; cert: angehefteter Fingerabdruck (selbst signiert), leer = normale Prüfung."""
    return AfterpartyClient(async_get_clientsession(hass), host, api_key, cert, lambda: hass.config.language)


async def _check_tls(hass: HomeAssistant, entry: AfterpartyConfigEntry) -> None:
    """Nur https; ein Eintrag von vor dem Anheften des Zertifikats heftet es einmal an (wie bei der Einrichtung)."""
    issue = f"https_required_{entry.entry_id}"
    if not entry.data[CONF_HOST].startswith("https://"):
        ir.async_create_issue(
            hass,
            DOMAIN,
            issue,
            is_fixable=False,
            severity=ir.IssueSeverity.ERROR,
            translation_key="https_required",
            translation_placeholders={"name": entry.title},
        )
        raise ConfigEntryError(translation_domain=DOMAIN, translation_key="https_only")
    ir.async_delete_issue(hass, DOMAIN, issue)
    if CONF_CERT in entry.data:
        return
    try:
        fingerprint, trusted = await peer_cert(entry.data[CONF_HOST])
    except AfterpartyError as err:
        raise ConfigEntryNotReady(str(err)) from err
    hass.config_entries.async_update_entry(entry, data={**entry.data, CONF_CERT: "" if trusted else fingerprint})


async def async_setup_entry(hass: HomeAssistant, entry: AfterpartyConfigEntry) -> bool:
    """Eintrag einrichten: Status holen, Ereignisstrom starten, Plattformen laden."""
    await _check_tls(hass, entry)
    client = create_client(hass, entry.data[CONF_HOST], entry.data[CONF_API_KEY], entry.data[CONF_CERT])
    coordinator = AfterpartyCoordinator(hass, entry, client)
    await coordinator.async_config_entry_first_refresh()
    entry.runtime_data = coordinator
    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    coordinator.start_push()
    return True


async def async_unload_entry(hass: HomeAssistant, entry: AfterpartyConfigEntry) -> bool:
    """Eintrag entladen; der Hintergrund-Task endet mit dem Eintrag."""
    return await hass.config_entries.async_unload_platforms(entry, PLATFORMS)

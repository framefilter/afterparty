"""Einrichtung: manuell (Adresse + API-Schlüssel), per Zeroconf, Neu-Anmeldung oder neue Adresse.

Nur https. Ein selbst signiertes Zertifikat wird beim ersten Kontakt angeheftet (SHA-256 im Eintrag); die
Erkennung per Zeroconf ändert die gespeicherte Adresse nie (eine gefälschte Anzeige im LAN bekäme sonst den
API-Schlüssel), sie meldet nur ein Problem; die neue Adresse trägt man über "Neu konfigurieren" ein.
"""

from __future__ import annotations

from collections.abc import Mapping
import logging
from typing import Any

import voluptuous as vol

from homeassistant.config_entries import ConfigFlow, ConfigFlowResult
from homeassistant.const import CONF_API_KEY, CONF_HOST, CONF_NAME
from homeassistant.core import HomeAssistant
from homeassistant.helpers import issue_registry as ir

from . import create_client
from .api import CannotConnect, Forbidden, InvalidAuth, AfterpartyError, host_id, normalize_url, peer_cert
from .const import CONF_CERT, DOMAIN, TXT_ID, TXT_NAME, TXT_SCHEME, TXT_VERSION

try:  # ab HA 2025.1
    from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo
except ImportError:  # pragma: no cover
    from homeassistant.components.zeroconf import ZeroconfServiceInfo

_LOGGER = logging.getLogger(__name__)

KEY_SCHEMA = vol.Schema({vol.Required(CONF_API_KEY): str})
HOST_SCHEMA = vol.Schema({vol.Required(CONF_HOST): str})


async def validate(hass: HomeAssistant, host: str, api_key: str, cert: str) -> dict[str, Any]:
    """Prüft Adresse und Schlüssel: GET /api/status, dann die wirkungslose Aktion "none".

    Die Aktion schlägt mit 403 fehl, wenn der Schlüssel nur lesen darf.
    """
    client = create_client(hass, host, api_key, cert)
    status = await client.get_status()
    await client.action("none")
    return status


async def trust(host: str) -> tuple[str, str]:
    """(Fingerabdruck, anzuheftender Wert): von einer Zertifizierungsstelle bestätigt -> "" (normale Prüfung)."""
    fingerprint, trusted = await peer_cert(host)
    return fingerprint, "" if trusted else fingerprint


def discovered_url(info: ZeroconfServiceInfo, scheme: str) -> str:
    """Basis-URL aus der Zeroconf-Anzeige (IPv6 in Klammern, Standardport weggelassen)."""
    host = info.host
    if ":" in host:  # IPv6
        host = f"[{host}]"
    port = info.port
    default = 443 if scheme == "https" else 80
    url = f"{scheme}://{host}" if not port or port == default else f"{scheme}://{host}:{port}"
    return normalize_url(url)


def https_host(raw: str) -> str:
    """Basis-URL aus der Eingabe; ValueError("invalid_host" | "https_required")."""
    try:
        host = normalize_url(raw)
    except ValueError as err:
        raise ValueError("invalid_host") from err
    if not host.startswith("https://"):
        raise ValueError("https_required")
    return host


def _error_key(err: Exception) -> str:
    if isinstance(err, InvalidAuth):
        return "invalid_auth"
    if isinstance(err, Forbidden):
        return "read_only_key"
    if isinstance(err, CannotConnect):
        return "cannot_connect"
    return "unknown"


class AfterpartyConfigFlow(ConfigFlow, domain=DOMAIN):
    """Config-Flow für Afterparty."""

    VERSION = 1

    def __init__(self) -> None:
        self._host: str | None = None
        self._device_id: str | None = None
        self._name: str | None = None
        self._fingerprint = ""
        self._cert: str | None = None  # anzuheftender Wert der Neu-Anmeldung

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Manuelle Einrichtung."""
        errors: dict[str, str] = {}
        if user_input is not None:
            try:
                host = https_host(user_input[CONF_HOST])
            except ValueError as err:
                errors[CONF_HOST] = str(err)
            else:
                api_key = user_input[CONF_API_KEY].strip()
                self._async_abort_entries_match({CONF_HOST: host})
                try:
                    _, cert = await trust(host)
                    status = await validate(self.hass, host, api_key, cert)
                except AfterpartyError as err:
                    errors["base"] = _error_key(err)
                except Exception:  # noqa: BLE001
                    _LOGGER.exception("Unerwarteter Fehler")
                    errors["base"] = "unknown"
                else:
                    # /api/status enthält keine Gerätekennung: Adresse als Ersatz
                    await self.async_set_unique_id(host_id(host))
                    self._abort_if_unique_id_configured()
                    return self.async_create_entry(
                        title=status.get("name") or host_id(host),
                        data={CONF_HOST: host, CONF_API_KEY: api_key, CONF_CERT: cert},
                    )
        return self.async_show_form(
            step_id="user",
            data_schema=self.add_suggested_values_to_schema(
                vol.Schema({vol.Required(CONF_HOST): str, vol.Required(CONF_API_KEY): str}),
                user_input,
            ),
            errors=errors,
        )

    async def async_step_zeroconf(self, discovery_info: ZeroconfServiceInfo) -> ConfigFlowResult:
        """Gefunden über _afterparty._tcp."""
        props = {str(k): str(v) for k, v in (discovery_info.properties or {}).items()}
        scheme = "https" if props.get(TXT_SCHEME) == "https" else "http"
        url = discovered_url(discovery_info, scheme)
        device_id = (props.get(TXT_ID) or "").lower() or host_id(url)

        await self.async_set_unique_id(device_id)
        # Schon eingerichtet: Adresse nie aus der Erkennung übernehmen, eine andere nur melden
        if entry := self.hass.config_entries.async_entry_for_domain_unique_id(DOMAIN, device_id):
            self._report_address(entry, url)
        self._abort_if_unique_id_configured()
        # Schon manuell unter derselben Adresse eingerichtet (Ersatzkennung aus der Adresse)?
        for entry in self._async_current_entries(include_ignore=False):
            if entry.data.get(CONF_HOST) == url or entry.unique_id == host_id(url):
                return self.async_abort(reason="already_configured")
        if scheme != "https":
            return self.async_abort(reason="https_required")

        self._host = url
        self._device_id = device_id
        self._name = props.get(TXT_NAME) or "Afterparty"
        self.context["title_placeholders"] = {CONF_NAME: self._name}
        self.context["configuration_url"] = url
        _LOGGER.debug("Afterparty gefunden: %s (%s, Version %s)", url, device_id, props.get(TXT_VERSION))
        return await self.async_step_zeroconf_confirm()

    def _report_address(self, entry: Any, url: str) -> None:
        """Anzeige mit anderer Adresse als gespeichert: Hinweis unter Reparaturen, Eintrag bleibt."""
        if entry.data.get(CONF_HOST) == url:
            return
        _LOGGER.info("Afterparty %s meldet sich unter %s (gespeichert: %s)", entry.title, url, entry.data.get(CONF_HOST))
        ir.async_create_issue(
            self.hass,
            DOMAIN,
            f"address_changed_{entry.entry_id}",
            is_fixable=False,
            severity=ir.IssueSeverity.WARNING,
            translation_key="address_changed",
            translation_placeholders={"name": entry.title, "host": url, "stored": entry.data.get(CONF_HOST, "")},
        )

    async def async_step_zeroconf_confirm(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        """Nach der Erkennung nur noch den API-Schlüssel abfragen."""
        assert self._host is not None
        errors: dict[str, str] = {}
        if user_input is not None:
            api_key = user_input[CONF_API_KEY].strip()
            try:
                _, cert = await trust(self._host)
                status = await validate(self.hass, self._host, api_key, cert)
            except AfterpartyError as err:
                errors["base"] = _error_key(err)
            except Exception:  # noqa: BLE001
                _LOGGER.exception("Unerwarteter Fehler")
                errors["base"] = "unknown"
            else:
                return self.async_create_entry(
                    title=status.get("name") or self._name or self._host,
                    data={CONF_HOST: self._host, CONF_API_KEY: api_key, CONF_CERT: cert},
                )
        return self.async_show_form(
            step_id="zeroconf_confirm",
            data_schema=KEY_SCHEMA,
            errors=errors,
            description_placeholders={CONF_NAME: self._name or "", CONF_HOST: self._host},
        )

    async def async_step_reauth(self, entry_data: Mapping[str, Any]) -> ConfigFlowResult:
        """Schlüssel (401) oder Zertifikat abgelehnt: neuen Schlüssel anfordern, aktuelles Zertifikat zeigen."""
        return await self.async_step_reauth_confirm()

    async def async_step_reauth_confirm(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        """Neuen API-Schlüssel eingeben; das gezeigte Zertifikat wird erst mit der Bestätigung angeheftet."""
        entry = self._get_reauth_entry()
        host = entry.data[CONF_HOST]
        errors: dict[str, str] = {}
        if self._cert is None:
            try:
                self._fingerprint, self._cert = await trust(host)
            except AfterpartyError:
                errors["base"] = "cannot_connect"
        if user_input is not None and self._cert is not None:
            api_key = user_input[CONF_API_KEY].strip()
            try:
                await validate(self.hass, host, api_key, self._cert)
            except AfterpartyError as err:
                errors["base"] = _error_key(err)
            except Exception:  # noqa: BLE001
                _LOGGER.exception("Unerwarteter Fehler")
                errors["base"] = "unknown"
            else:
                return self.async_update_reload_and_abort(
                    entry, data_updates={CONF_API_KEY: api_key, CONF_CERT: self._cert}
                )
        return self.async_show_form(
            step_id="reauth_confirm",
            data_schema=KEY_SCHEMA,
            errors=errors,
            description_placeholders={CONF_NAME: entry.title, CONF_HOST: host, "fingerprint": self._fingerprint},
        )

    async def async_step_reconfigure(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Neue Adresse von Hand (statt aus der Erkennung); Schlüssel bleibt, Zertifikat wird neu angeheftet."""
        entry = self._get_reconfigure_entry()
        errors: dict[str, str] = {}
        if user_input is not None:
            try:
                host = https_host(user_input[CONF_HOST])
                _, cert = await trust(host)
                await validate(self.hass, host, entry.data[CONF_API_KEY], cert)
            except ValueError as err:
                errors[CONF_HOST] = str(err)
            except AfterpartyError as err:
                errors["base"] = _error_key(err)
            else:
                ir.async_delete_issue(self.hass, DOMAIN, f"address_changed_{entry.entry_id}")
                return self.async_update_reload_and_abort(entry, data_updates={CONF_HOST: host, CONF_CERT: cert})
        return self.async_show_form(
            step_id="reconfigure",
            data_schema=self.add_suggested_values_to_schema(HOST_SCHEMA, {CONF_HOST: entry.data[CONF_HOST]}),
            errors=errors,
            description_placeholders={CONF_NAME: entry.title},
        )

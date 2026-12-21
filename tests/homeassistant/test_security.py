"""Sicherheit der Verbindung: nur https, angeheftetes Zertifikat, keine Adresse aus der Erkennung.

Ausführen (Repo-Wurzel):
    tests/homeassistant/run.sh
"""

from __future__ import annotations

import asyncio
import datetime
import hashlib
from ipaddress import ip_address
from pathlib import Path
import ssl
from unittest.mock import patch

import aiohttp
from aiohttp import web
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID
from pytest_homeassistant_custom_component.common import MockConfigEntry
import pytest

from homeassistant import config_entries
from homeassistant.config_entries import ConfigEntryState
from homeassistant.const import CONF_API_KEY, CONF_HOST
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from homeassistant.helpers import issue_registry as ir
from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo

from custom_components.afterparty.api import CertMismatch, AfterpartyClient, peer_cert
from custom_components.afterparty.const import CONF_CERT, DOMAIN

from lf_testdata import DEVICE_ID, HOST, KEY, STATUS

SETUP = "custom_components.afterparty.async_setup_entry"
PEER = "custom_components.afterparty.config_flow.peer_cert"
PEER_SETUP = "custom_components.afterparty.peer_cert"
FP = "ab" * 32
FP2 = "cd" * 32


def _self_signed(tmp: Path) -> tuple[ssl.SSLContext, str]:
    """Server-Kontext mit selbst signiertem Zertifikat und dessen SHA-256 (hex)."""
    key = ec.generate_private_key(ec.SECP256R1())
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "invoke")])
    now = datetime.datetime.now(datetime.UTC)
    cert = (
        x509.CertificateBuilder()
        .subject_name(name)
        .issuer_name(name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - datetime.timedelta(hours=1))
        .not_valid_after(now + datetime.timedelta(days=1))
        .sign(key, hashes.SHA256())
    )
    (tmp / "c.pem").write_bytes(cert.public_bytes(serialization.Encoding.PEM))
    (tmp / "k.pem").write_bytes(
        key.private_bytes(
            serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()
        )
    )
    ctx = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
    ctx.load_cert_chain(tmp / "c.pem", tmp / "k.pem")
    return ctx, hashlib.sha256(cert.public_bytes(serialization.Encoding.DER)).hexdigest()


@pytest.fixture
async def tls_server(tmp_path, socket_enabled):
    """Lautsprecher-Nachbildung über https mit selbst signiertem Zertifikat."""
    ctx, fp = _self_signed(tmp_path)
    app = web.Application()
    app.router.add_get("/api/status", lambda _: web.json_response(STATUS))
    runner = web.AppRunner(app)
    await runner.setup()
    site = web.TCPSite(runner, "127.0.0.1", 0, ssl_context=ctx)
    await site.start()
    port = site._server.sockets[0].getsockname()[1]
    yield f"https://127.0.0.1:{port}", fp
    await runner.cleanup()


async def test_pinned_cert(tls_server) -> None:
    """Richtiger Fingerabdruck: verbunden; falscher: CertMismatch; peer_cert liefert ihn, nicht vertraut."""
    url, fp = tls_server
    async with aiohttp.ClientSession() as session:
        assert (await AfterpartyClient(session, url, KEY, fp).get_status())["name"] == "Küche"
        with pytest.raises(CertMismatch):
            await AfterpartyClient(session, url, KEY, FP).get_status()
    assert await peer_cert(url) == (fp, False)


def _zc(ip: str = "192.168.1.23", scheme: str = "https", port: int = 443) -> ZeroconfServiceInfo:
    return ZeroconfServiceInfo(
        ip_address=ip_address(ip),
        ip_addresses=[ip_address(ip)],
        hostname="afterparty-aabbccddeeff.local.",
        name="Afterparty-aabbccddeeff._afterparty._tcp.local.",
        port=port,
        type="_afterparty._tcp.local.",
        properties={"name": "Küche", "version": "2.4.0", "id": DEVICE_ID, "scheme": scheme},
    )


async def test_zeroconf_keeps_host(hass: HomeAssistant, mock_entry) -> None:
    """Eine Erkennung mit neuer Adresse ändert den Eintrag nicht, sie meldet nur ein Problem."""
    mock_entry.add_to_hass(hass)
    with patch(SETUP, return_value=True):
        result = await hass.config_entries.flow.async_init(
            DOMAIN, context={"source": config_entries.SOURCE_ZEROCONF}, data=_zc("192.168.1.50", "http", 80)
        )
    assert result["type"] is FlowResultType.ABORT
    assert result["reason"] == "already_configured"
    assert mock_entry.data[CONF_HOST] == HOST
    issue = ir.async_get(hass).async_get_issue(DOMAIN, f"address_changed_{mock_entry.entry_id}")
    assert issue is not None
    assert issue.translation_placeholders["host"] == "http://192.168.1.50"


async def test_zeroconf_http_refused(hass: HomeAssistant) -> None:
    result = await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": config_entries.SOURCE_ZEROCONF}, data=_zc(scheme="http", port=80)
    )
    assert result["type"] is FlowResultType.ABORT
    assert result["reason"] == "https_required"


async def test_user_requires_https(hass: HomeAssistant, aioclient_mock) -> None:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": config_entries.SOURCE_USER})
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {CONF_HOST: "http://invoke.lan", CONF_API_KEY: KEY}
    )
    assert result["errors"] == {CONF_HOST: "https_required"}


@pytest.mark.parametrize(("trusted", "stored"), [(False, FP), (True, "")])
async def test_user_pins_cert(hass: HomeAssistant, aioclient_mock, trusted, stored) -> None:
    """Selbst signiert: Fingerabdruck beim ersten Kontakt gespeichert; von einer CA bestätigt: normale Prüfung."""
    aioclient_mock.get("https://invoke.lan/api/status", json=STATUS)
    aioclient_mock.post("https://invoke.lan/api/action", json={"ok": True})
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": config_entries.SOURCE_USER})
    with patch(PEER, return_value=(FP, trusted)), patch(SETUP, return_value=True):
        result = await hass.config_entries.flow.async_configure(
            result["flow_id"], {CONF_HOST: "invoke.lan", CONF_API_KEY: KEY}
        )
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["data"] == {CONF_HOST: "https://invoke.lan", CONF_API_KEY: KEY, CONF_CERT: stored}


async def test_setup_http_entry_refused(hass: HomeAssistant) -> None:
    """Alter Eintrag über http: nicht laden, Problem melden (der API-Schlüssel ginge im Klartext)."""
    entry = MockConfigEntry(
        domain=DOMAIN, unique_id=DEVICE_ID, data={CONF_HOST: "http://invoke.lan", CONF_API_KEY: KEY}
    )
    entry.add_to_hass(hass)
    assert not await hass.config_entries.async_setup(entry.entry_id)
    assert entry.state is ConfigEntryState.SETUP_ERROR
    assert ir.async_get(hass).async_get_issue(DOMAIN, f"https_required_{entry.entry_id}") is not None


async def test_setup_legacy_https_pins(hass: HomeAssistant, aioclient_mock) -> None:
    """Alter https-Eintrag ohne Fingerabdruck (bisher ohne Prüfung): beim Laden einmal anheften."""
    entry = MockConfigEntry(domain=DOMAIN, unique_id=DEVICE_ID, data={CONF_HOST: HOST, CONF_API_KEY: KEY})
    entry.add_to_hass(hass)

    async def run(_coordinator) -> None:
        return None

    with (
        patch(PEER_SETUP, return_value=(FP, False)),
        patch("custom_components.afterparty.AfterpartyCoordinator.async_config_entry_first_refresh", run),
        patch("custom_components.afterparty.AfterpartyCoordinator.start_push"),
        patch("homeassistant.config_entries.ConfigEntries.async_forward_entry_setups", return_value=None),
    ):
        assert await hass.config_entries.async_setup(entry.entry_id)
    assert entry.data[CONF_CERT] == FP


async def test_reauth_repins(hass: HomeAssistant, aioclient_mock, mock_entry) -> None:
    """Zertifikat gewechselt: die Neu-Anmeldung zeigt den neuen Fingerabdruck und heftet ihn erst nach Bestätigung an."""
    mock_entry.add_to_hass(hass)
    aioclient_mock.get(f"{HOST}/api/status", json=STATUS)
    aioclient_mock.post(f"{HOST}/api/action", json={"ok": True})
    with patch(PEER, return_value=(FP2, False)):
        result = await mock_entry.start_reauth_flow(hass)
        assert result["description_placeholders"]["fingerprint"] == FP2
        assert mock_entry.data[CONF_CERT] == FP
        with patch(SETUP, return_value=True):
            result = await hass.config_entries.flow.async_configure(result["flow_id"], {CONF_API_KEY: KEY})
    assert result["reason"] == "reauth_successful"
    assert mock_entry.data[CONF_CERT] == FP2


async def test_reconfigure_host(hass: HomeAssistant, aioclient_mock, mock_entry) -> None:
    """Neue Adresse nur von Hand (Neu konfigurieren), mit https und neuem Fingerabdruck."""
    mock_entry.add_to_hass(hass)
    aioclient_mock.get("https://192.168.1.50/api/status", json=STATUS)
    aioclient_mock.post("https://192.168.1.50/api/action", json={"ok": True})
    result = await mock_entry.start_reconfigure_flow(hass)
    assert result["step_id"] == "reconfigure"
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {CONF_HOST: "http://192.168.1.50"})
    assert result["errors"] == {CONF_HOST: "https_required"}
    with patch(PEER, return_value=(FP2, False)), patch(SETUP, return_value=True):
        result = await hass.config_entries.flow.async_configure(result["flow_id"], {CONF_HOST: "192.168.1.50"})
    assert result["reason"] == "reconfigure_successful"
    assert mock_entry.data[CONF_HOST] == "https://192.168.1.50"
    assert mock_entry.data[CONF_CERT] == FP2


async def test_coordinator_cert_mismatch_reauth(hass: HomeAssistant, aioclient_mock, mock_entry) -> None:
    """Anderes Zertifikat beim Laden: nicht verbinden, Neu-Anmeldung starten."""
    aioclient_mock.get(f"{HOST}/api/status", exc=aiohttp.ServerFingerprintMismatch(b"a", b"b", "invoke.lan", 443))
    mock_entry.add_to_hass(hass)
    assert not await hass.config_entries.async_setup(mock_entry.entry_id)
    await hass.async_block_till_done()
    flows = hass.config_entries.flow.async_progress()
    assert any(f["context"]["source"] == config_entries.SOURCE_REAUTH for f in flows)
    await asyncio.sleep(0)

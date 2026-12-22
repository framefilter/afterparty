"""Kleiner asynchroner Client für die JSON-API des Afterparty-Lautsprechers."""

from __future__ import annotations

import asyncio
import codecs
from collections.abc import AsyncIterator, Callable
import hashlib
import json
import ssl
from typing import Any

import aiohttp
from yarl import URL

from homeassistant.util.ssl import get_default_context, get_default_no_verify_context

from .const import REQUEST_TIMEOUT, SSE_READ_TIMEOUT


class AfterpartyError(Exception):
    """Allgemeiner Fehler der API."""


class CannotConnect(AfterpartyError):
    """Lautsprecher nicht erreichbar."""


class InvalidAuth(AfterpartyError):
    """API-Schlüssel ungültig (401)."""


class Forbidden(AfterpartyError):
    """Mit diesem Schlüssel nicht erlaubt (403, z. B. Schlüssel nur zum Lesen)."""


class NotFound(AfterpartyError):
    """Den Aufruf kennt der Lautsprecher nicht (ältere Version)."""


class CertMismatch(AfterpartyError):
    """Der Lautsprecher zeigt ein anderes Zertifikat als das angeheftete."""


async def peer_cert(base_url: str) -> tuple[str, bool]:
    """SHA-256 (hex) des Zertifikats unter base_url und ob die üblichen Zertifizierungsstellen es bestätigen.

    Selbst signiert (WEB_TLS="on"): nicht bestätigt, der Fingerabdruck wird angeheftet (beim ersten Kontakt).
    Let's Encrypt (WEB_TLS="acme"): bestätigt, dann die normale Prüfung (das Zertifikat wechselt alle paar Monate).
    """
    url = URL(base_url)
    fingerprint = await _cert_sha256(url, get_default_no_verify_context())
    try:
        await _cert_sha256(url, get_default_context())
    except ssl.SSLCertVerificationError:
        return fingerprint, False
    return fingerprint, True


async def _cert_sha256(url: URL, ctx: ssl.SSLContext) -> str:
    """Öffnet eine TLS-Verbindung und liefert den SHA-256 des Zertifikats der Gegenstelle."""
    try:
        _, writer = await asyncio.wait_for(
            asyncio.open_connection(url.host, url.port, ssl=ctx, server_hostname=url.host), REQUEST_TIMEOUT
        )
    except ssl.SSLCertVerificationError:
        raise
    except (OSError, TimeoutError) as err:
        raise CannotConnect(str(err) or type(err).__name__) from err
    der = writer.get_extra_info("ssl_object").getpeercert(binary_form=True)
    writer.close()
    return hashlib.sha256(der).hexdigest()


def normalize_url(host: str) -> str:
    """Macht aus "invoke.lan", "192.168.1.23:8080" oder "https://x/" eine Basis-URL ohne Schrägstrich (Vorgabe https)."""
    host = host.strip()
    if "://" not in host:
        host = f"https://{host}"
    url = URL(host)
    if url.scheme not in ("http", "https") or not url.host:
        raise ValueError(f"invalid address: {host}")
    # Pfad, Query und Fragment verwerfen; Standardport weglassen
    return str(url.origin()).rstrip("/")


def host_id(base_url: str) -> str:
    """Ersatzkennung aus der Adresse (wenn kein Zeroconf-id bekannt ist)."""
    url = URL(base_url)
    host = (url.host or "").lower()
    return host if url.is_default_port() else f"{host}:{url.port}"


class SSEParser:
    """Zerlegt einen Server-Sent-Events-Strom in (Ereignis, Daten)-Paare."""

    def __init__(self) -> None:
        self._buf = ""
        self._event = ""
        self._data: list[str] = []

    def feed(self, chunk: str) -> list[tuple[str, str]]:
        """Nimmt ein Stück Text an und liefert alle damit vollständigen Ereignisse."""
        self._buf += chunk.replace("\r\n", "\n").replace("\r", "\n")
        out: list[tuple[str, str]] = []
        while "\n" in self._buf:
            line, self._buf = self._buf.split("\n", 1)
            if line == "":
                # Leerzeile beendet ein Ereignis
                if self._data:
                    out.append((self._event or "message", "\n".join(self._data)))
                self._event, self._data = "", []
                continue
            if line.startswith(":"):
                continue  # Kommentar / Keepalive
            field, _, value = line.partition(":")
            value = value.removeprefix(" ")
            if field == "event":
                self._event = value
            elif field == "data":
                self._data.append(value)
        return out


class AfterpartyClient:
    """Zugriff auf /api/* mit API-Schlüssel."""

    def __init__(
        self,
        session: aiohttp.ClientSession,
        base_url: str,
        api_key: str,
        fingerprint: str = "",
        language: Callable[[], str] | None = None,
    ) -> None:
        """fingerprint: SHA-256 (hex) des angehefteten Zertifikats; leer = Prüfung über Zertifizierungsstellen.
        language: Sprache von Home Assistant (zur Laufzeit gelesen); Fehlertexte des Lautsprechers deutsch nur bei "de"."""
        self._language = language or (lambda: "en")
        self._session = session
        self.base_url = base_url.rstrip("/")
        self._headers = {"Authorization": f"Bearer {api_key}"}
        self._ssl: aiohttp.Fingerprint | bool = aiohttp.Fingerprint(bytes.fromhex(fingerprint)) if fingerprint else True


    def _german(self) -> bool:
        """Fehlertexte des Lautsprechers deutsch, wenn Home Assistant deutsch spricht."""
        return (self._language() or "").startswith("de")
    async def _request(self, method: str, path: str, body: dict[str, Any] | None = None) -> Any:
        try:
            async with self._session.request(
                method,
                f"{self.base_url}{path}",
                json=body,
                headers=self._headers,
                timeout=aiohttp.ClientTimeout(total=REQUEST_TIMEOUT),
                ssl=self._ssl,
            ) as resp:
                if resp.status == 401:
                    raise InvalidAuth(await _error_text(resp, self._german()))
                if resp.status == 403:
                    raise Forbidden(await _error_text(resp, self._german()))
                if resp.status == 404:
                    raise NotFound(f"HTTP 404: {await _error_text(resp, self._german())}")
                if resp.status >= 400:
                    raise AfterpartyError(f"HTTP {resp.status}: {await _error_text(resp, self._german())}")
                return await resp.json(content_type=None)
        except aiohttp.ServerFingerprintMismatch as err:
            raise CertMismatch(str(err)) from err
        except (aiohttp.ClientError, TimeoutError) as err:
            raise CannotConnect(str(err) or type(err).__name__) from err
        except ValueError as err:
            raise AfterpartyError(f"invalid response: {err}") from err

    async def get_status(self) -> dict[str, Any]:
        """GET /api/status."""
        return await self._request("GET", "/api/status")

    async def get_settings(self) -> dict[str, Any]:
        """GET /api/settings."""
        return await self._request("GET", "/api/settings")

    async def post(self, path: str, body: dict[str, Any] | None = None) -> Any:
        """POST mit JSON-Körper."""
        return await self._request("POST", path, body or {})

    async def action(self, action: str) -> None:
        """POST /api/action."""
        await self.post("/api/action", {"action": action})

    async def set_voice_muted(self, muted: bool) -> None:
        """POST /api/voice/mute: Mikrofon gezielt aus (True) oder an (False)."""
        await self.post("/api/voice/mute", {"muted": muted})

    async def set_volume(self, volume: int) -> None:
        """Lautstärke 0-100."""
        await self.post("/api/volume", {"volume": max(0, min(100, int(volume)))})

    async def volume_delta(self, delta: int) -> None:
        """Lautstärke relativ ändern."""
        await self.post("/api/volume", {"delta": int(delta)})

    async def set_mute(self, muted: bool) -> None:
        """Stummschalten."""
        await self.post("/api/mute", {"muted": bool(muted)})

    async def radio_play(self, index: int) -> None:
        """Gespeicherten Sender abspielen."""
        await self.post("/api/radio/play", {"index": int(index)})

    async def radio_url(self, name: str, url: str) -> None:
        """Beliebigen Stream als Webradio abspielen."""
        await self.post("/api/radio/url", {"name": name, "url": url, "uuid": ""})

    async def radio_stop(self) -> None:
        """Player (und Briefing) anhalten."""
        await self.post("/api/radio/stop")

    async def announce(
        self,
        url: str | None = None,
        tone: str | None = None,
        volume: int | None = None,
        name: str | None = None,
    ) -> None:
        """Durchsage über der Musik."""
        body: dict[str, Any] = {}
        if url:
            body["url"] = url
        if tone:
            body["tone"] = tone
        if volume:
            body["volume"] = int(volume)
        if name:
            body["name"] = name
        await self.post("/api/announce", body)

    async def briefing_start(self) -> None:
        """Briefing starten."""
        await self.post("/api/briefing/start")

    async def events(self) -> AsyncIterator[tuple[str, Any]]:
        """Liest /api/events und liefert (Ereignis, JSON-Daten), bis die Verbindung endet."""
        timeout = aiohttp.ClientTimeout(total=None, connect=REQUEST_TIMEOUT, sock_read=SSE_READ_TIMEOUT)
        headers = {**self._headers, "Accept": "text/event-stream"}
        try:
            async with self._session.get(
                f"{self.base_url}/api/events", headers=headers, timeout=timeout, ssl=self._ssl
            ) as resp:
                if resp.status == 401:
                    raise InvalidAuth(await _error_text(resp, self._german()))
                if resp.status >= 400:
                    raise AfterpartyError(f"HTTP {resp.status}: {await _error_text(resp, self._german())}")
                parser = SSEParser()
                decoder = _Utf8Decoder()
                stream = resp.content
                while True:
                    chunk = await stream.readany()
                    if not chunk:
                        break
                    for event, data in parser.feed(decoder.decode(chunk)):
                        try:
                            yield event, json.loads(data)
                        except ValueError:
                            continue  # kaputter Rahmen: überspringen
        except aiohttp.ServerFingerprintMismatch as err:
            raise CertMismatch(str(err)) from err
        except (aiohttp.ClientError, TimeoutError) as err:
            raise CannotConnect(str(err) or type(err).__name__) from err
        raise CannotConnect("event stream ended")


class _Utf8Decoder:
    """UTF-8-Dekodierung über Stückgrenzen hinweg (Umlaute können geteilt ankommen)."""

    def __init__(self) -> None:
        self._dec = codecs.getincrementaldecoder("utf-8")(errors="replace")

    def decode(self, chunk: bytes) -> str:
        return self._dec.decode(chunk)


async def _error_text(resp: aiohttp.ClientResponse, german: bool = False) -> str:
    """Fehlermeldung aus {"error": "<deutsch>", "errorEn": "<englisch>"} in der Sprache von Home Assistant."""
    try:
        text = await resp.text()
    except (aiohttp.ClientError, TimeoutError, UnicodeDecodeError):
        return f"HTTP {resp.status}"
    try:
        data = json.loads(text)
    except ValueError:
        return text.strip()[:200] or f"HTTP {resp.status}"
    if isinstance(data, dict) and (data.get("errorEn") or data.get("error")):
        first, second = ("error", "errorEn") if german else ("errorEn", "error")
        return str(data.get(first) or data[second])
    return f"HTTP {resp.status}"

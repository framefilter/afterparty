"""Fügt einen neuen Lautsprecher hinzu wie die ESPHome-Integration von Home Assistant, mit deren Client aioesphomeapi.

Aufruf (von den Go-Tests): python pairing_client.py <host> <port> <Schlüssel base64>
Ausgabe: eine Zeile je Prüfung; Rückgabewert 0, wenn alles stimmt.
"""

import asyncio
import sys

from aioesphomeapi import (
    ZERO_NOISE_PSK,
    APIClient,
    InvalidEncryptionKeyAPIError,
    RequiresEncryptionAPIError,
)


async def main(host: str, port: int, key: str) -> int:
    ok = True

    def check(name: str, cond: bool, detail: object = "") -> None:
        nonlocal ok
        print(("ok    " if cond else "FEHLER ") + name + (f" ({detail})" if detail and not cond else ""))
        ok = ok and cond

    # 1. Home Assistant verbindet sich mit einem entdeckten Gerät ohne Schlüssel
    gone = asyncio.Event()

    async def on_stop(expected: bool) -> None:
        gone.set()

    first = APIClient(host, port, None, client_info="afterparty-test")
    await first.connect(on_stop=on_stop, login=True)
    info = await first.device_info()
    check("neu: koppelbar", info.api_encryption_supported and info.api_encryption_provisionable, info)
    entities, _ = await first.list_entities_services()
    check("neu: Entitäten", len(entities) > 0)
    # 2. ... gibt ihm über eine zweite Verbindung einen Schlüssel
    pair = APIClient(host, port, None, noise_psk=ZERO_NOISE_PSK)
    await pair.connect(login=True)
    check("Schlüssel angenommen", await pair.noise_encryption_set_key(key.encode()))
    await pair.disconnect(force=True)
    try:
        await asyncio.wait_for(gone.wait(), 5)
        check("erste Verbindung getrennt", True)
    except asyncio.TimeoutError:
        check("erste Verbindung getrennt", False)
    # 3. ... und verbindet sich damit neu
    for name, psk, err in (
        ("ohne Schlüssel abgewiesen", None, RequiresEncryptionAPIError),
        ("Koppelschlüssel abgewiesen", ZERO_NOISE_PSK, InvalidEncryptionKeyAPIError),
    ):
        try:
            c = APIClient(host, port, None, noise_psk=psk)
            await c.connect(login=True)
            check(name, False, "verbunden")
        except err:
            check(name, True)
    cli = APIClient(host, port, None, noise_psk=key)
    await cli.connect(login=True)
    info = await cli.device_info()
    check("gekoppelt", not info.api_encryption_provisionable, info)
    # 4. Gerät in Home Assistant entfernt: Schlüssel zurück, wieder koppelbar
    check("Schlüssel zurückgenommen", await cli.noise_encryption_set_key(b""))
    await cli.disconnect(force=True)
    again = APIClient(host, port, None)
    await again.connect(login=True)
    check("wieder koppelbar", (await again.device_info()).api_encryption_provisionable)
    await again.disconnect(force=True)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(asyncio.run(main(sys.argv[1], int(sys.argv[2]), sys.argv[3])))

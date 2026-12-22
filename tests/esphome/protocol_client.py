"""Prüft den ESPHome-API-Server des Lautsprechers mit aioesphomeapi, dem Client von Home Assistant.

Aufruf (von den Go-Tests): python protocol_client.py <host> <port> <Schlüssel base64>
Ausgabe: eine Zeile je Prüfung; Rückgabewert 0, wenn alles stimmt.
"""

import asyncio
import base64
import os
import sys

from aioesphomeapi import (
    APIClient,
    InvalidEncryptionKeyAPIError,
    RequiresEncryptionAPIError,
    SwitchInfo,
    SwitchState,
)


async def main(host: str, port: int, key: str) -> int:
    ok = True

    def check(name: str, cond: bool, detail: object = "") -> None:
        nonlocal ok
        print(("ok    " if cond else "FEHLER ") + name + (f" ({detail})" if detail and not cond else ""))
        ok = ok and cond

    cli = APIClient(host, port, None, noise_psk=key, client_info="afterparty-test")
    await cli.connect(login=True)
    info = await cli.device_info()
    check("Geräteinfo", info.name == "testlautsprecher" and info.api_encryption_supported, info)
    entities, _ = await cli.list_entities_services()
    check("Entitäten", any(isinstance(e, SwitchInfo) and e.object_id == "mikrofon" for e in entities), entities)
    states: list = []
    got = asyncio.Event()

    def on_state(s):
        states.append(s)
        got.set()

    cli.subscribe_states(on_state)
    await asyncio.wait_for(got.wait(), 5)
    check("Zustand", any(isinstance(s, SwitchState) and s.key == 7 and s.state for s in states), states)
    cli.switch_command(7, False)
    await asyncio.sleep(0.3)
    await cli.disconnect()

    wrong = base64.b64encode(os.urandom(32)).decode()
    try:
        bad = APIClient(host, port, None, noise_psk=wrong)
        await bad.connect(login=True)
        check("falscher Schlüssel abgewiesen", False, "verbunden")
    except InvalidEncryptionKeyAPIError:
        check("falscher Schlüssel abgewiesen", True)
    try:
        plain = APIClient(host, port, None)
        await plain.connect(login=True)
        check("ohne Verschlüsselung abgewiesen", False, "verbunden")
    except RequiresEncryptionAPIError:
        check("ohne Verschlüsselung abgewiesen", True)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(asyncio.run(main(sys.argv[1], int(sys.argv[2]), sys.argv[3])))

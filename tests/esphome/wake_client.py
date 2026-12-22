"""Aktivierungswort aus Home Assistant (config/custom_wake_words) über aioesphomeapi, wie Home Assistant es anbietet.

Aufruf (vom Go-Test TestESPHomeExternalWithAioesphomeapi): python wake_client.py <host> <port> <Schlüssel base64> <URL der
Beschreibung> <Größe> <SHA-256>. Erwartet: angeboten als "Download from HA - Hey Computer"; gewählt lädt der
Lautsprecher es und trennt die Verbindung; danach heißt es "Hey Computer", der Lautsprecher trennt noch einmal und
meldet beim dritten Verbinden beide aktiven Wörter. Ausgabe: eine Zeile je Prüfung; Rückgabewert 0, wenn alles stimmt.
"""

import asyncio
import sys

from aioesphomeapi import APIClient
from aioesphomeapi.model import VoiceAssistantExternalWakeWord


async def session(host, port, key, offer):
    """Eine Verbindung: Konfiguration lesen; liefert Client, Konfiguration und ein Ereignis für die Trennung."""
    stopped = asyncio.Event()

    async def on_stop(expected):
        stopped.set()

    cli = APIClient(host, port, None, noise_psk=key, client_info="afterparty-test")
    await cli.connect(on_stop=on_stop, login=True)
    cfg = await cli.get_voice_assistant_configuration(5, external_wake_words=[offer])
    return cli, cfg, stopped


async def closed(stopped, seconds):
    try:
        await asyncio.wait_for(stopped.wait(), seconds)
        return True
    except asyncio.TimeoutError:
        return False


async def main(host, port, key, url, size, sha):
    ok = True

    def check(name, cond, detail=""):
        nonlocal ok
        print(("ok    " if cond else "FEHLER ") + name + (f" ({detail})" if detail and not cond else ""))
        ok = ok and cond

    offer = VoiceAssistantExternalWakeWord(id="hey_computer", wake_word="Hey Computer", trained_languages=["en"],
                                           model_type="micro", model_size=size, model_hash=sha, url=url)
    names = lambda cfg: {w.id: w.wake_word for w in cfg.available_wake_words}
    cli, cfg, stopped = await session(host, port, key, offer)
    check("angeboten zum Laden", names(cfg).get("ha_hey_computer") == "Download from HA - Hey Computer", names(cfg))
    await cli.set_voice_assistant_configuration(["ha_hey_computer", "hey_jarvis"])
    check("nach dem Laden getrennt", await closed(stopped, 10))
    await cli.disconnect()

    cli, cfg, stopped = await session(host, port, key, offer)
    check("geladen unter seiner Wortform", names(cfg).get("ha_hey_computer") == "Hey Computer", names(cfg))
    check("noch einmal getrennt", await closed(stopped, 5))
    await cli.disconnect()

    cli, cfg, stopped = await session(host, port, key, offer)
    check("alle aktiven Wörter gemeldet", list(cfg.active_wake_words) == ["ha_hey_computer", "hey_jarvis"], cfg.active_wake_words)
    check("bleibt verbunden", not await closed(stopped, 2))
    await cli.disconnect()
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(asyncio.run(main(sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4], int(sys.argv[5]), sys.argv[6])))
